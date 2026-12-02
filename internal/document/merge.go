package document

import (
	"context"
	"fmt"
	"io"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
)

func init() { api.DisableConfigDir() }

const ErrInvalidPDF = failure.InvalidPDF

// Merge writes the merged PDF in input order. Callers own the streams
// and should discard any output when Merge returns an error.
func Merge(ctx context.Context, inputs []io.ReadSeeker, output io.Writer) error {
	if err := limits.CheckCount(len(inputs)); err != nil {
		return err
	}
	if err := checkInputSizes(ctx, inputs); err != nil {
		return err
	}

	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	if err := api.MergeRaw(ctx, inputs, output, false, conf); err != nil {
		if canceled := ctx.Err(); canceled != nil {
			return canceled
		}
		return fmt.Errorf("%w: %w", ErrInvalidPDF, err)
	}
	return ctx.Err()
}

func checkInputSizes(ctx context.Context, inputs []io.ReadSeeker) error {
	var total int64
	for i, input := range inputs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if input == nil {
			return fmt.Errorf("%w at input %d: missing stream", failure.ReadInput, i+1)
		}
		size, err := input.Seek(0, io.SeekEnd)
		if err != nil {
			return fmt.Errorf("%w at input %d: %w", failure.ReadInput, i+1, err)
		}
		if size > limits.MaxBytes-total {
			return limits.ErrSize
		}
		total += size
		if _, err := input.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("%w at input %d: %w", failure.ReadInput, i+1, err)
		}
	}

	return ctx.Err()
}
