package document

import (
	"archive/zip"
	"context"
	"fmt"
	"image"
	"io"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
	"pdfworkbench/internal/preview"
)

func safePixels(w, h int) bool {
	const maxPixels = 32_000_000
	return w > 0 && h > 0 && w <= 16000 && h <= 16000 && w <= maxPixels/h
}

func imageConfig(src io.ReadSeeker) (image.Config, error) {
	cfg, format, err := image.DecodeConfig(src)
	if err != nil || (format != "jpeg" && format != "png") {
		return cfg, failure.InvalidImage
	}
	if !safePixels(cfg.Width, cfg.Height) {
		return cfg, failure.ImageTooLarge
	}
	_, err = src.Seek(0, io.SeekStart)
	return cfg, err
}

func importImages(ctx context.Context, task request.Task, conf *model.Configuration, dst io.Writer) error {
	opts := task.Import
	if opts == nil || (opts.Paper != "A4" && opts.Paper != "Letter") || !validMargin(opts.Margin, 100) {
		return failure.InvalidOptions
	}
	conf.Cmd = model.IMPORTIMAGES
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
	for i, src := range task.Inputs {
		if err := ctx.Err(); err != nil {
			return err
		}
		cfg, err := imageConfig(src)
		if err != nil {
			return fmt.Errorf("image %d: %w", i+1, err)
		}
		page := paper
		if cfg.Width > cfg.Height {
			page.Width, page.Height = page.Height, page.Width
		}
		margin := opts.Margin * pointsPerMM
		fit := min((page.Width-2*margin)/float64(cfg.Width), (page.Height-2*margin)/float64(cfg.Height))
		imp := pdfcpu.DefaultImportConfig()
		imp.PageDim, imp.Pos, imp.Scale, imp.ScaleAbs = &page, types.Center, fit, true
		refs, err := pdfcpu.NewPagesForImage(ctx, doc.XRefTable, src, parent, imp)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("image %d: %w: %w", i+1, failure.InvalidImage, err)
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

// ExportImages reports the actual format after opening the PDF and counting its pages.
func ExportImages(ctx context.Context, task request.Task, dst io.Writer, module []byte) (request.Format, error) {
	var format request.Format
	opts := task.Export
	if len(task.Inputs) != 1 || dst == nil || opts == nil ||
		(opts.Kind != "png" && opts.Kind != "jpeg") || (opts.DPI != 72 && opts.DPI != 150 && opts.DPI != 300) {
		return format, failure.InvalidOptions
	}
	if err := rewindInputs(ctx, task.Inputs); err != nil {
		return format, err
	}
	src := task.Inputs[0]
	size, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return format, fmt.Errorf("%w: %w", failure.ReadInput, err)
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return format, fmt.Errorf("%w: %w", failure.ReadInput, err)
	}
	doc, err := preview.OpenForExport(ctx, src, size, module)
	if err != nil {
		return format, err
	}
	defer doc.Close()

	ext := opts.Kind
	if ext == "jpeg" {
		ext = "jpg"
	}
	if doc.Pages == 1 {
		format = request.Format{Name: "page-001." + ext, MIME: "image/" + opts.Kind}
		return format, doc.EncodePage(ctx, 1, opts.DPI, opts.Kind, dst)
	}
	format = task.Tool.Format()
	archive := zip.NewWriter(dst)
	for page := 1; page <= doc.Pages; page++ {
		if err := ctx.Err(); err != nil {
			return format, err
		}
		item, err := archive.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("page-%0*d.%s", max(3, len(fmt.Sprint(doc.Pages))), page, ext), Method: zip.Store})
		if err != nil {
			return format, err
		}
		if err := doc.EncodePage(ctx, page, opts.DPI, opts.Kind, item); err != nil {
			return format, err
		}
	}
	return format, archive.Close()
}
