package main

import (
	"errors"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
)

type message func(*core.Scope) string

type localizedError struct {
	message message
	cause   error
}

func (e localizedError) Error() string { return e.cause.Error() }
func (e localizedError) Unwrap() error { return e.cause }

func fileError(text func(*core.Scope, string) string, name string, cause error) error {
	return localizedError{message: func(cx *core.Scope) string { return text(cx, name) }, cause: cause}
}

func failureMessage(err error) message {
	var localized localizedError
	if errors.As(err, &localized) {
		return localized.message
	}
	switch failure.Classify(err) {
	case failure.TooFew:
		return locales.ChooseFiles
	case failure.TooMany:
		return func(cx *core.Scope) string { return locales.TooMany(cx, limits.MaxFiles) }
	case failure.KeepOnePage:
		return locales.KeepOnePage
	case failure.InvalidOptions:
		return locales.InvalidOptions
	case failure.InvalidPDF:
		return locales.InvalidPDF
	case failure.InvalidImage:
		return locales.InvalidImage
	case failure.InvalidDocument:
		return locales.InvalidDocument
	case failure.UnsupportedFormat:
		return locales.UnsupportedDocumentFormat
	case failure.DocumentTooLarge:
		return locales.DocumentTooLarge
	case failure.ImageTooLarge:
		return locales.ImageTooLarge
	case failure.UnsupportedText:
		return locales.UnsupportedText
	case failure.WrongPassword:
		return locales.WrongPassword
	case failure.OwnerPassword:
		return locales.OwnerPassword
	case failure.AlreadyEncrypted:
		return locales.AlreadyEncrypted
	case failure.NotEncrypted:
		return locales.NotEncrypted
	case failure.NoImages:
		return locales.NoImages
	case failure.UnsupportedImages:
		return locales.UnsupportedImages
	case failure.NoText:
		return locales.NoText
	case failure.NoForm:
		return locales.NoForm
	case failure.UnsupportedForm:
		return locales.UnsupportedForm
	case failure.OCRUnavailable:
		return locales.OcrUnavailable
	case failure.OCRNoResult:
		return locales.OcrNoResult
	case failure.ReadInput:
		return locales.ReadInputFailed
	case "engineUnavailable":
		return locales.EngineUnavailable
	case "engineStartFailed":
		return locales.EngineStartFailed
	case "engineCrashed":
		return locales.EngineCrashed
	case "engineLoadFailed":
		return locales.EngineLoadFailed
	default:
		return locales.ProcessingFailed
	}
}
