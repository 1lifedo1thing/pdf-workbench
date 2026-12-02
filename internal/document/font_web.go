//go:build js && wasm

package document

import (
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

func loadWatermarkFont(data []byte) (*sfnt.Font, error) { return opentype.Parse(data) }
