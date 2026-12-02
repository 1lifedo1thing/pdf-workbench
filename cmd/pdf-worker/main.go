//go:build js && wasm

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"syscall/js"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func main() {
	message := js.Global().Get("pdfTask")
	js.Global().Delete("pdfTask")
	result, info, err := generate(message.Get("options").String(), message.Get("inputs"), message.Get("pdfium"), message.Get("font"))
	if err != nil {
		js.Global().Call("postMessage", map[string]any{"error": string(failure.Classify(err))})
		return
	}

	data := js.Global().Get("Uint8Array").New(len(result))
	js.CopyBytesToJS(data, result)
	buffer := data.Get("buffer")
	warnings := make([]any, len(info.Warnings))
	for i, warning := range info.Warnings {
		warnings[i] = string(warning)
	}
	js.Global().Call("postMessage", map[string]any{
		"result": buffer, "name": info.Format.Name, "mime": info.Format.MIME,
		"originalBytes": float64(info.OriginalBytes), "outputBytes": float64(info.OutputBytes), "originalUsed": info.OriginalUsed, "partial": info.Partial,
		"warnings": warnings,
	}, []any{buffer})
}

func generate(options string, buffers, pdfium, font js.Value) ([]byte, request.Result, error) {
	var task request.Task
	if err := json.Unmarshal([]byte(options), &task); err != nil {
		return nil, request.Result{}, failure.InvalidOptions
	}
	count := buffers.Length()
	if err := task.Tool.CheckInputs(count); err != nil {
		return nil, request.Result{}, err
	}

	inputs := make([]io.ReadSeeker, 0, count)
	for i := range count {
		buf := buffers.Index(i)
		view := js.Global().Get("Uint8Array").New(buf)
		data := make([]byte, view.Length())
		js.CopyBytesToGo(data, view)
		inputs = append(inputs, bytes.NewReader(data))
		buffers.SetIndex(i, js.Null())
	}

	var out bytes.Buffer
	task.Inputs = inputs
	task.WatermarkFont = copyBuffer(font)
	task.Progress = func(done, total int) {
		js.Global().Call("postMessage", map[string]any{"done": done, "total": total})
	}
	result, err := runTask(context.Background(), task, &out, copyBuffer(pdfium))
	if err != nil {
		return nil, request.Result{}, err
	}
	return out.Bytes(), result, nil
}

func copyBuffer(buffer js.Value) []byte {
	if buffer.IsUndefined() {
		return nil
	}
	view := js.Global().Get("Uint8Array").New(buffer)
	data := make([]byte, view.Length())
	js.CopyBytesToGo(data, view)
	return data
}
