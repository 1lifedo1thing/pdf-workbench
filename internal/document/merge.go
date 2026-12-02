package document

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"pdfworkbench/internal/document/limits"
)

func init() { api.DisableConfigDir() }

var ErrInvalidPDF = errors.New("无法合并，请确认 PDF 完整且已解除密码保护")

// Merge writes the merged PDF in input order. Callers own the streams
// and should discard any output when Merge returns an error.
func Merge(ctx context.Context, inputs []io.ReadSeeker, output io.Writer) error {
	if err := limits.CheckCount(len(inputs)); err != nil {
		return err
	}
	var total int64
	for i, input := range inputs {
		if err := ctx.Err(); err != nil {
			return err
		}
		size, err := input.Seek(0, io.SeekEnd)
		if err != nil {
			return fmt.Errorf("无法读取第 %d 个 PDF：%w", i+1, err)
		}
		if size > limits.MaxBytes-total {
			return limits.ErrSize
		}
		total += size
		if _, err := input.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("无法读取第 %d 个 PDF：%w", i+1, err)
		}
	}

	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	if err := api.MergeRaw(ctx, inputs, output, false, conf); err != nil {
		if canceled := ctx.Err(); canceled != nil {
			return canceled
		}
		return fmt.Errorf("%w：%w", ErrInvalidPDF, err)
	}
	return ctx.Err()
}

// UserMessage keeps detailed parser errors out of the UI.
func UserMessage(err error) string {
	if errors.Is(err, ErrInvalidPDF) {
		return ErrInvalidPDF.Error()
	}
	return err.Error()
}
