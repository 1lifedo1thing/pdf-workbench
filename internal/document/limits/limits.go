package limits

import (
	"errors"
	"fmt"
)

const (
	MinFiles = 2
	MaxFiles = 32
	MaxBytes = 64 << 20
)

var (
	ErrTooFew  = fmt.Errorf("请至少选择 %d 个 PDF", MinFiles)
	ErrTooMany = fmt.Errorf("最多选择 %d 个文件", MaxFiles)
	ErrSize    = errors.New("PDF 总大小超过 64 MiB")
)

func CheckCount(n int) error {
	switch {
	case n < MinFiles:
		return ErrTooFew
	case n > MaxFiles:
		return ErrTooMany
	default:
		return nil
	}
}
