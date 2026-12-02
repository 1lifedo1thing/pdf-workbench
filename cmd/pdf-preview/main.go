//go:build js && wasm

package main

import (
	"bytes"
	"context"
	"syscall/js"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/preview"
)

func main() {
	worker := js.Global()
	input := worker.Get("pdfPreviewInput")
	worker.Delete("pdfPreviewInput")
	view := worker.Get("Uint8Array").New(input)
	data := make([]byte, view.Length())
	js.CopyBytesToGo(data, view)
	doc, err := preview.Open(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		worker.Call("postMessage", map[string]any{"error": string(failure.Classify(err)), "fatal": true})
		return
	}

	type renderRequest struct {
		page, side int
	}
	requests := make(chan renderRequest, 1)
	render := js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := args[0].Get("data")
		requests <- renderRequest{page: data.Get("page").Int(), side: data.Get("side").Int()}
		return nil
	})
	worker.Set("onmessage", render)
	worker.Call("postMessage", map[string]any{"pages": doc.Pages})
	for req := range requests {
		result, err := doc.Render(req.page, req.side)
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
