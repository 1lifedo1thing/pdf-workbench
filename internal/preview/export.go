package preview

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"math"

	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/requests"

	"pdfworkbench/internal/document/failure"
)

// PageSize reports the visible, rotated page size in points.
func (d *Document) PageSize(page int) (float64, float64, error) {
	if page < 1 || page > d.Pages {
		return 0, 0, failure.InvalidOptions
	}
	size, err := d.pdf.FPDF_GetPageSizeByIndexF(&requests.FPDF_GetPageSizeByIndexF{Document: d.ref, Index: page - 1})
	if err != nil {
		return 0, 0, err
	}
	return float64(size.Size.Width), float64(size.Size.Height), nil
}

func (d *Document) EncodePage(ctx context.Context, page, dpi int, kind string, dst io.Writer) error {
	return d.WithPixels(ctx, page, dpi, func(pixels image.Image) error {
		if kind == "png" {
			return png.Encode(dst, pixels)
		}
		return jpeg.Encode(dst, pixels, &jpeg.Options{Quality: 90})
	})
}

// WithPixels renders one visible page. The image belongs to the callback.
func (d *Document) WithPixels(ctx context.Context, page, dpi int, use func(image.Image) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	w, h, err := d.PageSize(page)
	if err != nil {
		return err
	}
	w = math.Ceil(w * float64(dpi) / 72)
	h = math.Ceil(h * float64(dpi) / 72)
	if !(w >= 1 && h >= 1 && w <= 12000 && h <= 12000 && w*h <= 24_000_000) {
		return failure.ImageTooLarge
	}
	rendered, err := d.pdf.RenderPageInDPI(&requests.RenderPageInDPI{
		Page: requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: page - 1}},
		DPI:  dpi, RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT, RenderForm: true,
	})
	if err != nil {
		return err
	}
	defer rendered.Cleanup()
	if err := ctx.Err(); err != nil {
		return err
	}
	pixels, err := opaquePixels(rendered.Result.RenderedImage, rendered.Result.HasTransparency)
	if err != nil {
		return err
	}
	return use(pixels)
}

func opaquePixels(pixels image.Image, transparent bool) (image.Image, error) {
	if pixels == nil {
		return nil, errors.New("renderer returned no image")
	}
	if !transparent {
		return pixels, nil
	}
	// PDFium stores straight alpha even though go-pdfium exposes an RGBA.
	rgba := pixels.(*image.RGBA)
	source := &image.NRGBA{Pix: rgba.Pix, Stride: rgba.Stride, Rect: rgba.Rect}
	opaque := image.NewRGBA(source.Bounds())
	draw.Draw(opaque, opaque.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(opaque, opaque.Bounds(), source, source.Bounds().Min, draw.Over)
	return opaque, nil
}
