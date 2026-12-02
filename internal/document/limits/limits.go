package limits

import "pdfworkbench/internal/document/failure"

const MinFiles = 2

const ErrTooFew = failure.TooFew

func CheckCount(n int) error {
	if n < MinFiles {
		return ErrTooFew
	}
	return nil
}
