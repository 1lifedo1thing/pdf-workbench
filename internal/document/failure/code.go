// Package failure names document failures independently of the UI language.
package failure

import "errors"

type Code string

const (
	TooFew     Code = "tooFew"
	TooMany    Code = "tooMany"
	TooLarge   Code = "tooLarge"
	InvalidPDF Code = "invalidPDF"
	ReadInput  Code = "readInput"
	Merge      Code = "mergeFailed"
)

func (code Code) Error() string { return string(code) }

// Classify preserves known failures and hides internal error details from the worker protocol.
func Classify(err error) Code {
	var code Code
	if errors.As(err, &code) {
		return code
	}
	return Merge
}
