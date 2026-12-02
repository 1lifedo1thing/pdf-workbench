//go:build js && wasm

package main

import (
	"bytes"
	"context"
	"io"
	"syscall/js"

	"pdfworkbench/internal/document"
	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
)

func main() {
	inputs := js.Global().Get("pdfInputs")
	js.Global().Delete("pdfInputs")
	result, err := merge(inputs)
	if err != nil {
		js.Global().Call("postMessage", map[string]any{"error": string(failure.Classify(err))})
		return
	}

	data := js.Global().Get("Uint8Array").New(len(result))
	js.CopyBytesToJS(data, result)
	buffer := data.Get("buffer")
	js.Global().Call("postMessage", map[string]any{"result": buffer}, []any{buffer})
}

func merge(buffers js.Value) ([]byte, error) {
	count := buffers.Length()
	if err := limits.CheckCount(count); err != nil {
		return nil, err
	}

	inputs := make([]io.ReadSeeker, 0, count)
	remaining := limits.MaxBytes
	for i := range count {
		buf := buffers.Index(i)
		size := buf.Get("byteLength").Int()
		if size > remaining {
			return nil, limits.ErrSize
		}
		remaining -= size
		data := make([]byte, size)
		js.CopyBytesToGo(data, js.Global().Get("Uint8Array").New(buf))
		inputs = append(inputs, bytes.NewReader(data))
		buffers.SetIndex(i, js.Null())
	}

	var out bytes.Buffer
	if err := document.Merge(context.Background(), inputs, &out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
