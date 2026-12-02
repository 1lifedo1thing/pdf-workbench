//go:build !js || !wasm

package document

import (
	"context"
	"io"

	"pdfworkbench/internal/preview"
)

func openContentDocument(ctx context.Context, src io.ReadSeeker, size int64, module []byte) (contentDocument, error) {
	return preview.OpenForExport(ctx, src, size, module)
}
