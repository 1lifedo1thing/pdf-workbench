//go:build js && wasm && !conversion

package main

import (
	"bytes"
	"context"

	"pdfworkbench/internal/document"
	"pdfworkbench/internal/document/request"
)

func runTask(ctx context.Context, task request.Task, out *bytes.Buffer, pdfium []byte) (request.Result, error) {
	return document.Generate(ctx, task, out, func() error { out.Reset(); return nil }, pdfium)
}
