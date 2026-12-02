//go:build !js

package document

import (
	"context"
	"io"

	"pdfworkbench/internal/conversion"
	"pdfworkbench/internal/document/request"
)

func generateConversion(ctx context.Context, task request.Task, dst io.Writer) (Result, error) {
	return conversion.Generate(ctx, task, dst, watermarkFontData)
}
