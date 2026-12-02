//go:build !js || !wasm

package document

import (
	_ "embed"
	"sync"

	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

//go:embed fonts/WorkbenchSansSC-Regular.ttf
var watermarkFontData []byte

var watermarkFont = sync.OnceValues(func() (*sfnt.Font, error) {
	return opentype.Parse(watermarkFontData)
})

func loadWatermarkFont(_ []byte) (*sfnt.Font, error) { return watermarkFont() }
