package document

import (
	"archive/zip"
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/tiff"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func safePixels(w, h int) bool {
	const maxPixels = 32_000_000
	return w > 0 && h > 0 && w <= 16000 && h <= 16000 && w <= maxPixels/h
}

func previewImage(ctx context.Context, task request.Task, dst io.Writer) error {
	if len(task.Inputs) != 1 || dst == nil || task.PreviewSide < 1 || task.PreviewSide > 1280 {
		return failure.InvalidOptions
	}
	if err := rewindInputs(ctx, task.Inputs); err != nil {
		return err
	}
	src := task.Inputs[0]
	if _, _, err := imageConfig(src, ""); err != nil {
		return err
	}
	pixels, _, err := image.Decode(&cancellableReader{ctx: ctx, Reader: src})
	if err != nil {
		return fmt.Errorf("%w: %w", failure.InvalidImage, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	box := pixels.Bounds()
	scale := min(1, float64(task.PreviewSide)/float64(max(box.Dx(), box.Dy())))
	size := image.Rect(0, 0, max(1, int(float64(box.Dx())*scale)), max(1, int(float64(box.Dy())*scale)))
	thumb := image.NewRGBA(size)
	draw.Draw(thumb, size, image.White, image.Point{}, draw.Src)
	xdraw.ApproxBiLinear.Scale(thumb, size, pixels, box, draw.Over, nil)
	return jpeg.Encode(cancellableWriter{ctx, dst}, thumb, &jpeg.Options{Quality: 82})
}

func imageConfig(src io.ReadSeeker, expected string) (image.Config, string, error) {
	cfg, format, err := image.DecodeConfig(src)
	if err != nil || (expected != "" && expected != format) ||
		(format != "jpeg" && format != "png" && format != "webp" && format != "tiff") {
		return cfg, format, failure.InvalidImage
	}
	if !safePixels(cfg.Width, cfg.Height) {
		return cfg, format, failure.ImageTooLarge
	}
	_, err = src.Seek(0, io.SeekStart)
	return cfg, format, err
}

func importImages(ctx context.Context, task request.Task, conf *model.Configuration, dst io.Writer) error {
	opts := task.Import
	if opts == nil || (opts.Paper != "A4" && opts.Paper != "Letter") || !validMargin(opts.Margin, 100) {
		return failure.InvalidOptions
	}
	conf.Cmd = model.IMPORTIMAGES
	conf.Limits.MaxImagePixels = 32_000_000
	paper := *types.PaperSize[opts.Paper]
	doc, err := pdfcpu.CreateContextWithXRefTable(conf, &paper)
	if err != nil {
		return err
	}
	parent, err := doc.Pages()
	if err != nil {
		return err
	}
	tree, err := doc.DereferenceDict(*parent)
	if err != nil {
		return err
	}
	for i := range len(task.Inputs) + len(task.ImageInputs) {
		if err := ctx.Err(); err != nil {
			return err
		}
		refs, err := importImagePages(ctx, task, doc, parent, paper, i)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			if err := doc.SetValid(*ref); err != nil {
				return err
			}
			if err := model.AppendPageTree(ref, 1, tree); err != nil {
				return err
			}
			doc.PageCount++
		}
	}
	return api.Write(ctx, doc, dst, conf)
}

func importImagePages(ctx context.Context, task request.Task, doc *model.Context, parent *types.IndirectRef, paper types.Dim, index int) ([]*types.IndirectRef, error) {
	var src io.ReadSeeker
	if len(task.ImageInputs) > 0 {
		open := task.ImageInputs[index]
		if open == nil {
			return nil, failure.ReadInput
		}
		file, err := open()
		if err != nil {
			return nil, err
		}
		defer file.Close()
		src = file
	} else {
		src = task.Inputs[index]
	}
	expected, _ := task.Tool.ImageImportKind()
	cfg, kind, err := imageConfig(src, expected)
	if err != nil {
		return nil, fmt.Errorf("image %d: %w", index+1, err)
	}
	if cfg.Width > cfg.Height {
		paper.Width, paper.Height = paper.Height, paper.Width
	}
	margin := task.Import.Margin * pointsPerMM
	fit := min((paper.Width-2*margin)/float64(cfg.Width), (paper.Height-2*margin)/float64(cfg.Height))
	imp := pdfcpu.DefaultImportConfig()
	imp.PageDim, imp.Pos, imp.Scale, imp.ScaleAbs = &paper, types.Center, fit, true
	if kind == "tiff" {
		// TIFF frames can have different dimensions. Fit each independently.
		imp.Scale = 1 - 2*margin/min(paper.Width, paper.Height)
		imp.ScaleAbs = false
	}
	refs, err := pdfcpu.NewPagesForImage(ctx, doc.XRefTable, src, parent, imp)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("image %d: %w: %w", index+1, failure.InvalidImage, err)
	}
	return refs, nil
}

// ExportImages reports the actual format after opening the PDF and counting its pages.
func ExportImages(ctx context.Context, task request.Task, dst io.Writer, module []byte) (request.Format, error) {
	var format request.Format
	opts := task.Export
	direct, ok := task.Tool.ImageExportKind()
	if !ok || len(task.Inputs) != 1 || dst == nil || opts == nil || (opts.DPI != 72 && opts.DPI != 150 && opts.DPI != 300) {
		return format, failure.InvalidOptions
	}
	kind := opts.Kind
	if direct != "" {
		kind = direct
	}
	if kind != "png" && kind != "jpeg" && kind != "tiff" {
		return format, failure.InvalidOptions
	}
	doc, err := openPDFium(ctx, task, module)
	if err != nil {
		return format, err
	}
	defer doc.Close()

	var pngBuffer imagePNGBuffer
	pngEncoder := png.Encoder{BufferPool: &pngBuffer}
	encode := func(page int, dst io.Writer) error {
		return doc.WithPixels(ctx, page, opts.DPI, func(pixels image.Image) error {
			dst := cancellableWriter{ctx, dst}
			switch kind {
			case "tiff":
				return tiff.Encode(dst, pixels, &tiff.Options{Compression: tiff.Deflate})
			case "png":
				return pngEncoder.Encode(dst, pixels)
			default:
				return jpeg.Encode(dst, pixels, &jpeg.Options{Quality: 90})
			}
		})
	}
	ext := kind
	if ext == "jpeg" {
		ext = "jpg"
	}
	if doc.PageCount() == 1 {
		format = request.Format{Name: "page-001." + ext, MIME: "image/" + kind}
		return format, encode(1, dst)
	}
	format = task.Tool.Format()
	archive := zip.NewWriter(dst)
	for page := 1; page <= doc.PageCount(); page++ {
		if err := ctx.Err(); err != nil {
			return format, err
		}
		item, err := archive.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("page-%0*d.%s", max(3, len(fmt.Sprint(doc.PageCount()))), page, ext), Method: zip.Store})
		if err != nil {
			return format, err
		}
		if err := encode(page, item); err != nil {
			return format, err
		}
	}
	return format, archive.Close()
}

// A single export encodes pages in sequence, so it needs one PNG buffer.
type imagePNGBuffer struct{ buffer *png.EncoderBuffer }

func (b *imagePNGBuffer) Get() *png.EncoderBuffer { return b.buffer }
func (b *imagePNGBuffer) Put(buffer *png.EncoderBuffer) {
	b.buffer = buffer
}

type cancellableWriter struct {
	ctx context.Context
	io.Writer
}

func (w cancellableWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.Writer.Write(p)
}
