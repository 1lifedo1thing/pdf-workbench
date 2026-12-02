//go:build js && wasm

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"syscall/js"

	"pdfworkbench/internal/document"
	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
	"pdfworkbench/internal/document/request"
)

func main() {
	message := js.Global().Get("pdfTask")
	js.Global().Delete("pdfTask")
	result, err := generate(message.Get("options").String(), message.Get("inputs"))
	if err != nil {
		js.Global().Call("postMessage", map[string]any{"error": string(failure.Classify(err))})
		return
	}

	data := js.Global().Get("Uint8Array").New(len(result))
	js.CopyBytesToJS(data, result)
	buffer := data.Get("buffer")
	js.Global().Call("postMessage", map[string]any{"result": buffer}, []any{buffer})
}

func generate(options string, buffers js.Value) ([]byte, error) {
	var task request.Task
	if err := json.Unmarshal([]byte(options), &task); err != nil {
		return nil, failure.InvalidOptions
	}
	count := buffers.Length()
	if err := task.Tool.CheckInputs(count); err != nil {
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
	task.Inputs = inputs
	if err := document.Run(context.Background(), task, &out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
