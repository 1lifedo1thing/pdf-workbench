//go:build js && wasm && conversion

package main

import (
	"bytes"
	"context"

	"pdfworkbench/internal/conversion"
	"pdfworkbench/internal/document/request"
)

func runTask(ctx context.Context, task request.Task, out *bytes.Buffer, _ []byte) (request.Result, error) {
	if task.Tool == request.PDFToExcel {
		return request.Result{Format: task.Tool.Format()}, conversion.ExportSpreadsheet(ctx, task, out)
	}
	return conversion.New(task.WatermarkFont).Generate(ctx, task, out)
}
