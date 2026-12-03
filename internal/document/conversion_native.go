//go:build !js

package document

import (
	"context"
	"io"

	"pdfworkbench/internal/conversion"
	"pdfworkbench/internal/document/request"
)

var converter = conversion.New(watermarkFontData)

func generateConversion(ctx context.Context, task request.Task, dst io.Writer) (Result, error) {
	return converter.Generate(ctx, task, dst)
}

func exportSpreadsheet(ctx context.Context, task request.Task, dst io.Writer) error {
	return conversion.ExportSpreadsheet(ctx, task, dst)
}
