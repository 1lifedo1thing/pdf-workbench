//go:build js && wasm && conversion

package main

import (
	"bytes"
	"context"

	"pdfworkbench/internal/conversion"
	"pdfworkbench/internal/document/request"
)

func runTask(ctx context.Context, task request.Task, out *bytes.Buffer, _ []byte) (request.Result, error) {
	return conversion.Generate(ctx, task, out, task.WatermarkFont)
}
