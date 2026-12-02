//go:build js && wasm

package main

import (
	"context"
	"syscall/js"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
	"pdfworkbench/internal/preview"
)

func main() {
	worker := js.Global()
	input := worker.Get("pdfPreviewInput")
	worker.Delete("pdfPreviewInput")
	if input.Get("byteLength").Int() > limits.MaxBytes {
		worker.Call("postMessage", map[string]any{"error": string(limits.ErrSize), "fatal": true})
		return
	}
	view := worker.Get("Uint8Array").New(input)
	data := make([]byte, view.Length())
	js.CopyBytesToGo(data, view)
	doc, err := preview.Open(context.Background(), data)
	if err != nil {
		worker.Call("postMessage", map[string]any{"error": string(failure.Classify(err)), "fatal": true})
		return
	}

	requests := make(chan int, 1)
	render := js.FuncOf(func(_ js.Value, args []js.Value) any {
		requests <- args[0].Get("data").Int()
		return nil
	})
	worker.Set("onmessage", render)
	worker.Call("postMessage", map[string]any{"pages": doc.Pages})
	for page := range requests {
		result, err := doc.Render(page)
		if err != nil {
			worker.Call("postMessage", map[string]any{"error": "previewFailed"})
			continue
		}
		view := worker.Get("Uint8Array").New(len(result))
		js.CopyBytesToJS(view, result)
		buffer := view.Get("buffer")
		worker.Call("postMessage", map[string]any{"image": buffer}, []any{buffer})
	}
}
