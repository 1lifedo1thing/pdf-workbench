//go:build js && wasm

package preview

import (
	"bytes"
	"context"
	"image/jpeg"
	"io"

	"pdfworkbench/internal/document/failure"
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

	pixels, err := opaquePixels(rendered.Result.RenderedImage, rendered.Result.HasTransparency)
	if err != nil {
		return nil, err
	}

	// The standard library encoder runs in the browser's Go WASM instance
	// instead of executing libjpeg inside the nested interpreter.
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, pixels, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return encoded.Bytes(), nil
}

func OpenForExport(ctx context.Context, src io.ReadSeeker, size int64, module []byte) (*Document, error) {
	if len(module) == 0 {
		return nil, failure.Code("engineLoadFailed")
	}
	return OpenWithModule(ctx, src, size, module)
}
