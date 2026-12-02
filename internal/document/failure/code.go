// Package failure names document failures independently of the UI language.
package failure

import "errors"

type Code string

const (
	TooFew            Code = "tooFew"
	TooMany           Code = "tooMany"
	InvalidPDF        Code = "invalidPDF"
	InvalidImage      Code = "invalidImage"
	InvalidDocument   Code = "invalidDocument"
	UnsupportedFormat Code = "unsupportedFormat"
	DocumentTooLarge  Code = "documentTooLarge"
	ImageTooLarge     Code = "imageTooLarge"
	UnsupportedText   Code = "unsupportedText"
	ReadInput         Code = "readInput"
	InvalidOptions    Code = "invalidOptions"
	KeepOnePage       Code = "keepOnePage"
	WrongPassword     Code = "wrongPassword"
	OwnerPassword     Code = "ownerPassword"
	AlreadyEncrypted  Code = "alreadyEncrypted"
	NotEncrypted      Code = "notEncrypted"
	NoImages          Code = "noImages"
	UnsupportedImages Code = "unsupportedImages"
	NoText            Code = "noText"
	NoForm            Code = "noForm"
	UnsupportedForm   Code = "unsupportedForm"
	OCRUnavailable    Code = "ocrUnavailable"
	OCRNoResult       Code = "ocrNoResult"
	Processing        Code = "processingFailed"
)

func (code Code) Error() string { return string(code) }

// Classify preserves known failures and hides internal error details from the worker protocol.
func Classify(err error) Code {
	var code Code
	if errors.As(err, &code) {
		return code
	}
	return Processing
}
