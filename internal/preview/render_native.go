//go:build !js || !wasm

package preview

import (
	"errors"

	"github.com/klippa-app/go-pdfium/requests"
)

func (d *Document) Render(page, side int) ([]byte, error) {
	req, err := d.renderRequest(page, side)
	if err != nil {
		return nil, err
	}
	rendered, err := d.pdf.RenderToFile(&requests.RenderToFile{
		RenderPageInPixels: req,
		OutputTarget:       requests.RenderToFileOutputTargetBytes,
		OutputFormat:       requests.RenderToFileOutputFormatJPG,
		OutputQuality:      82,
	})
	if err != nil {
		return nil, err
	}
	if rendered.ImageBytes == nil {
		return nil, errors.New("renderer returned no image")
	}
	return *rendered.ImageBytes, nil
}
