//go:build js && wasm

package preview

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
)

func (d *Document) Render(page, side int) ([]byte, error) {
	req, err := d.renderRequest(page, side)
	if err != nil {
		return nil, err
	}
	rendered, err := d.pdf.RenderPageInPixels(req)
	if err != nil {
		return nil, err
	}
	defer rendered.Cleanup()

	pixels := rendered.Result.RenderedImage
	if pixels == nil {
		return nil, errors.New("renderer returned no image")
	}
	if rendered.Result.HasTransparency {
		// PDFium stores straight alpha even though go-pdfium exposes an RGBA.
		rgba := pixels.(*image.RGBA)
		source := &image.NRGBA{Pix: rgba.Pix, Stride: rgba.Stride, Rect: rgba.Rect}
		opaque := image.NewRGBA(source.Bounds())
		draw.Draw(opaque, opaque.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(opaque, opaque.Bounds(), source, source.Bounds().Min, draw.Over)
		pixels = opaque
	}

	// The standard library encoder runs in the browser's Go WASM instance
	// instead of executing libjpeg inside the nested interpreter.
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, pixels, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return encoded.Bytes(), nil
}
