package document

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/filter"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
	"pdfworkbench/internal/ocr"
)

type contentDocument interface {
	PageCount() int
	PageSize(int) (float64, float64, error)
	Text(int) (string, error)
	TextBoxes(context.Context, int) ([]request.TextBox, error)
	WithPixels(context.Context, int, int, func(image.Image) error) error
	Close()
}

func openPDFium(ctx context.Context, task request.Task, module []byte) (contentDocument, error) {
	if err := task.Tool.CheckInputs(len(task.Inputs)); err != nil {
		return nil, err
	}
	if err := rewindInputs(ctx, task.Inputs); err != nil {
		return nil, err
	}
	src := task.Inputs[0]
	size, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", failure.ReadInput, err)
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("%w: %w", failure.ReadInput, err)
	}
	return openContentDocument(ctx, src, size, module)
}

func exportText(ctx context.Context, task request.Task, dst io.Writer, module []byte) error {
	doc, err := openPDFium(ctx, task, module)
	if err != nil {
		return err
	}
	defer doc.Close()
	var indexed []string
	var found bool
	bytesRead := 0
	var engine ocr.Engine
	defer func() {
		if engine != nil {
			engine.Close()
		}
	}()
	for page := 1; page <= doc.PageCount(); page++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		text, err := doc.Text(page)
		if err != nil {
			return err
		}
		if task.Tool == request.SearchPDF && utf8.RuneCountInString(strings.TrimSpace(text)) < 30 {
			if engine == nil {
				language := task.OCRLanguage
				if language == "" {
					language = "chi_sim+eng"
				}
				engine, err = ocr.Open(ctx, language)
				if err != nil {
					return fmt.Errorf("%w: %w", failure.OCRUnavailable, err)
				}
			}
			const dpi = 200
			err = doc.WithPixels(ctx, page, dpi, func(pixels image.Image) error {
				bounds := pixels.Bounds()
				gray := image.NewGray(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
				draw.Draw(gray, gray.Bounds(), pixels, bounds.Min, draw.Src)
				recognized, err := ocr.RecognizeBest(ctx, engine, gray, dpi)
				if err != nil {
					return err
				}
				var words []string
				for _, word := range readOCRWords(recognized.TSV, gray.Rect.Dx(), gray.Rect.Dy()) {
					words = append(words, word.text)
				}
				if len(words) > 0 {
					text = strings.Join(words, " ")
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		found = found || strings.TrimSpace(text) != ""
		if task.Tool == request.SearchPDF {
			bytesRead += len(text)
			if bytesRead > 16<<20 {
				return failure.ImageTooLarge
			}
			indexed = append(indexed, text)
			if task.Progress != nil {
				task.Progress(page, doc.PageCount())
			}
			continue
		}
		if page > 1 {
			if _, err := io.WriteString(dst, "\n\f\n"); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(dst, text); err != nil {
			return err
		}
	}
	if !found {
		return failure.NoText
	}
	if task.Tool == request.SearchPDF {
		return json.NewEncoder(dst).Encode(indexed)
	}
	return ctx.Err()
}

func validRegion(region request.Region, pages int) bool {
	return region.Page >= 1 && region.Page <= pages &&
		region.X >= 0 && region.Y >= 0 && region.Width > 0 && region.Height > 0 &&
		region.X+region.Width <= 1 && region.Y+region.Height <= 1
}

// visibleBox uses the intersection with the media box used by PDF readers.
func visibleBox(attrs *model.InheritedPageAttrs) types.Rectangle {
	box := *attrs.MediaBox
	if crop := attrs.CropBox; crop != nil {
		box.LL.X, box.LL.Y = max(box.LL.X, crop.LL.X), max(box.LL.Y, crop.LL.Y)
		box.UR.X, box.UR.Y = min(box.UR.X, crop.UR.X), min(box.UR.Y, crop.UR.Y)
	}
	return box
}

func pdfRegion(attrs *model.InheritedPageAttrs, region request.Region) *types.Rectangle {
	box := visibleBox(attrs)
	x, y, w, h := region.X, region.Y, region.Width, region.Height
	switch (attrs.Rotate%360 + 360) % 360 {
	case 90:
		x, y, w, h = y, 1-x-w, h, w
	case 180:
		x, y = 1-x-w, 1-y-h
	case 270:
		x, y, w, h = 1-y-h, x, h, w
	}
	return types.RectForWidthAndHeight(
		box.LL.X+x*box.Width(), box.LL.Y+(1-y-h)*box.Height(), w*box.Width(), h*box.Height(),
	)
}

func redactPDF(ctx context.Context, task request.Task, dst io.Writer, module []byte) error {
	doc, err := openPDFium(ctx, task, module)
	if err != nil {
		return err
	}
	defer doc.Close()
	if len(task.Regions) == 0 || len(task.Regions) > 10_000 {
		return failure.InvalidOptions
	}
	masks := make(map[int][]request.Region)
	for _, r := range task.Regions {
		if !validRegion(r, doc.PageCount()) {
			return failure.InvalidOptions
		}
		masks[r.Page] = append(masks[r.Page], r)
	}

	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	out, err := pdfcpu.CreateContextWithXRefTable(conf, types.PaperSize["A4"])
	if err != nil {
		return err
	}
	parent, err := out.Pages()
	if err != nil {
		return err
	}
	tree, err := out.DereferenceDict(*parent)
	if err != nil {
		return err
	}
	for page := 1; page <= doc.PageCount(); page++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		width, height, err := doc.PageSize(page)
		if err != nil {
			return err
		}
		var imageRef types.IndirectRef
		err = doc.WithPixels(ctx, page, 300, func(source image.Image) error {
			pixels, ok := source.(*image.RGBA)
			if !ok {
				return failure.Processing
			}
			bounds := pixels.Bounds()
			w, h := float64(bounds.Dx()), float64(bounds.Dy())
			for _, r := range masks[page] {
				// Round outward and include a pixel for edge antialiasing.
				mask := image.Rect(
					int(math.Floor(r.X*w))-1, int(math.Floor(r.Y*h))-1,
					int(math.Ceil((r.X+r.Width)*w))+1, int(math.Ceil((r.Y+r.Height)*h))+1,
				).Add(bounds.Min).Intersect(bounds)
				draw.Draw(pixels, mask, image.NewUniform(color.Black), image.Point{}, draw.Src)
			}
			var err error
			imageRef, err = losslessRedactedPage(ctx, out, pixels)
			return err
		})
		if err != nil {
			return err
		}
		if err := appendRasterPage(out, parent, tree, width, height, imageRef); err != nil {
			return err
		}
		if task.Progress != nil {
			task.Progress(page, doc.PageCount())
		}
	}
	return api.Write(ctx, out, dst, conf)
}

// Store only the masked RGB bytes. Build the image stream directly to avoid
// encoding PNG and immediately decoding it while importing each page.
func losslessRedactedPage(ctx context.Context, out *model.Context, img *image.RGBA) (types.IndirectRef, error) {
	var packed bytes.Buffer
	compressor, err := zlib.NewWriterLevel(&packed, zlib.BestSpeed)
	if err != nil {
		return types.IndirectRef{}, err
	}
	width, height := img.Rect.Dx(), img.Rect.Dy()
	row := make([]byte, width*3)
	for y := 0; y < height; y++ {
		if ctx.Err() != nil {
			return types.IndirectRef{}, ctx.Err()
		}
		source := img.Pix[y*img.Stride : y*img.Stride+width*4]
		for x := 0; x < width; x++ {
			copy(row[x*3:x*3+3], source[x*4:x*4+3])
		}
		if _, err := compressor.Write(row); err != nil {
			return types.IndirectRef{}, err
		}
	}
	if err := compressor.Close(); err != nil {
		return types.IndirectRef{}, err
	}
	dict := types.Dict{
		"Type": types.Name("XObject"), "Subtype": types.Name("Image"),
		"ColorSpace": types.Name("DeviceRGB"), "BitsPerComponent": types.Integer(8),
		"Width": types.Integer(width), "Height": types.Integer(height),
		"Length": types.Integer(packed.Len()), "Filter": types.Name(filter.Flate),
	}
	length := int64(packed.Len())
	ref, err := out.IndRefForNewObject(types.StreamDict{
		Dict: dict, Raw: packed.Bytes(), StreamLength: &length, FilterPipeline: []types.PDFFilter{{Name: filter.Flate}},
	})
	if err != nil {
		return types.IndirectRef{}, err
	}
	return *ref, nil
}

func appendRasterPage(out *model.Context, parent *types.IndirectRef, tree types.Dict, w, h float64, imageRef types.IndirectRef) error {
	content, err := newPDFStream(out, []byte(fmt.Sprintf("q %.6f 0 0 %.6f 0 0 cm /Im0 Do Q\n", w, h)))
	if err != nil {
		return err
	}
	page, err := out.IndRefForNewObject(types.Dict{
		"Type": types.Name("Page"), "Parent": *parent, "MediaBox": types.RectForDim(w, h).Array(),
		"Resources": types.Dict{"XObject": types.Dict{"Im0": imageRef}}, "Contents": content,
	})
	if err != nil {
		return err
	}
	if err := out.SetValid(*page); err != nil {
		return err
	}
	if err := model.AppendPageTree(page, 1, tree); err != nil {
		return err
	}
	out.PageCount++
	return nil
}
