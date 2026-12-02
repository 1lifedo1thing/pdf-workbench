package limits

import "pdfworkbench/internal/document/failure"

const (
	MinFiles = 2
	MaxFiles = 32
)

const (
	ErrTooFew  = failure.TooFew
	ErrTooMany = failure.TooMany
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
