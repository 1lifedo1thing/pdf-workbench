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
	data := copyBuffer(worker.Get("pdfPreviewInput"))
	worker.Delete("pdfPreviewInput")
	module := copyBuffer(worker.Get("pdfPreviewModule"))
	worker.Delete("pdfPreviewModule")
	doc, err := preview.OpenWithModule(context.Background(), bytes.NewReader(data), int64(len(data)), module)
	if err != nil {
		worker.Call("postMessage", map[string]any{"error": string(failure.Classify(err)), "fatal": true})
		return
	}

	type renderRequest struct {
		page, side int
		geometry   bool
	}
	requests := make(chan renderRequest, 1)
	render := js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := args[0].Get("data")
		requests <- renderRequest{page: data.Get("page").Int(), side: data.Get("side").Int(), geometry: data.Get("geometry").Truthy()}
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
		reply := map[string]any{"image": buffer}
		if req.geometry {
			width, height, err := doc.PageSize(req.page)
			if err != nil {
				worker.Call("postMessage", map[string]any{"error": "previewFailed"})
				continue
			}
			reply["width"], reply["height"] = width, height
		}
		worker.Call("postMessage", reply, []any{buffer})
	}
}

func copyBuffer(buffer js.Value) []byte {
	view := js.Global().Get("Uint8Array").New(buffer)
	data := make([]byte, view.Length())
	js.CopyBytesToGo(data, view)
	return data
}
