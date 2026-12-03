//go:build js && wasm

package document

import (
	"context"
	"io"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func generateConversion(_ context.Context, _ request.Task, _ io.Writer) (Result, error) {
	// Web conversions use the separately loaded conversion worker.
	return Result{}, failure.UnsupportedFormat
}

func exportSpreadsheet(_ context.Context, _ request.Task, _ io.Writer) error {
	return failure.UnsupportedFormat
}
