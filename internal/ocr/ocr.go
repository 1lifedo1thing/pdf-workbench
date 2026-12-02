package ocr

import "context"

type Engine interface {
	Recognize(context.Context, []byte, int, int, int) (string, error)
	Close()
}

func languageID(language string) (uint64, bool) {
	switch language {
	case "chi_sim+eng":
		return 0, true
	case "eng":
		return 1, true
	case "chi_sim":
		return 2, true
	}
	return 0, false
}
