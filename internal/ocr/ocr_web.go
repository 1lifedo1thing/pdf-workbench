//go:build js && wasm

package ocr

import (
	"context"
	"errors"
	"syscall/js"
)

type webEngine struct {
	adapter js.Value
}

func Open(ctx context.Context, language string) (engine Engine, err error) {
	if _, ok := languageID(language); !ok {
		return nil, errors.New("unsupported OCR language")
	}
	engineJS := js.Global().Get("pdfOCR")
	if engineJS.IsUndefined() {
		return nil, errors.New("OCR Worker engine is unavailable")
	}
	return &webEngine{adapter: engineJS}, ctx.Err()
}

func (e *webEngine) Recognize(ctx context.Context, data []byte, w, h, dpi int) (text string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if jsErr, ok := recovered.(js.Error); ok {
				err = jsErr
				return
			}
			panic(recovered)
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	address := e.adapter.Call("allocate", len(data))
	defer e.adapter.Call("free", address)
	js.CopyBytesToJS(e.adapter.Call("input", address, len(data)), data)
	return e.adapter.Call("recognize", address, w, h, dpi).String(), nil
}

func (*webEngine) Close() {}
