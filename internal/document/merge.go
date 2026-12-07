package document

import (
	"context"
	"fmt"
	"io"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/fault"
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
	if output == nil {
		return fmt.Errorf("%w: %w", ErrInvalidPDF, api.ErrMissingPDFWriter)
	}
	if err := rewindInputs(ctx, inputs); err != nil {
		return err
	}

	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	conf.Cmd = model.MERGECREATE
	conf.MergeBookmarkMode = model.MergeBookmarkModePreserve
	if err := mergePDFs(ctx, inputs, output, conf); err != nil {
		if canceled := ctx.Err(); canceled != nil {
			return canceled
		}
		return fmt.Errorf("%w: %w", ErrInvalidPDF, err)
	}
	return ctx.Err()
}

func mergePDFs(ctx context.Context, inputs []io.ReadSeeker, output io.Writer, conf *model.Configuration) (err error) {
	defer fault.Catch(&err)
	var result *model.Context
	destinationNames := make(map[string]bool)
	for i, input := range inputs {
		src, err := api.ReadAndValidate(ctx, input, conf)
		if err != nil {
			return fmt.Errorf("merge input %d: %w", i+1, err)
		}
		if err := prepareMergeDestinations(ctx, src, destinationNames); err != nil {
			return fmt.Errorf("merge input %d destinations: %w", i+1, err)
		}
		if result == nil {
			result = src
			result.EnsureVersionForWriting()
			continue
		}
		if result.XRefTable.Version() < model.V20 && src.XRefTable.Version() == model.V20 {
			return fmt.Errorf("merge input %d: %w", i+1, pdfcpu.ErrUnsupportedVersion)
		}
		if src.RootDict["Names"] != nil {
			// pdfcpu uses the catalog entry to decide whether to append or replace
			// its name tree cache. Keep it present after the first named input.
			if _, err := result.NamesDict(); err != nil {
				return fmt.Errorf("merge input %d name trees: %w", i+1, err)
			}
		}
		if err := pdfcpu.MergeXRefTables(ctx, fmt.Sprint(i), src, result, false, false); err != nil {
			return fmt.Errorf("merge input %d: %w", i+1, err)
		}
	}
	if conf.OptimizeBeforeWriting {
		if err := api.OptimizeContext(ctx, result); err != nil {
			return err
		}
	}
	return api.WriteContext(ctx, result, output)
}

func rewindInputs(ctx context.Context, inputs []io.ReadSeeker) error {
	for i, input := range inputs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if input == nil {
			return fmt.Errorf("%w at input %d: missing stream", failure.ReadInput, i+1)
		}
		if _, err := input.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("%w at input %d: %w", failure.ReadInput, i+1, err)
		}
	}

	return ctx.Err()
}
