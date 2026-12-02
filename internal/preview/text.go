package preview

import (
	"strings"

	"github.com/klippa-app/go-pdfium/requests"

	"pdfworkbench/internal/document/failure"
)

func (d *Document) Text(page int) (string, error) {
	if page < 1 || page > d.Pages {
		return "", failure.InvalidOptions
	}
	textPage, err := d.pdf.FPDFText_LoadPage(&requests.FPDFText_LoadPage{
		Page: requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: page - 1}},
	})
	if err != nil {
		return "", err
	}
	defer d.pdf.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: textPage.TextPage})
	count, err := d.pdf.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: textPage.TextPage})
	if err != nil {
		return "", err
	}
	if count.Count <= 0 {
		return "", nil
	}
	if count.Count > 2_000_000 {
		return "", failure.ImageTooLarge
	}
	text, err := d.pdf.FPDFText_GetText(&requests.FPDFText_GetText{TextPage: textPage.TextPage, Count: count.Count})
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(strings.TrimRight(text.Text, "\x00"), "\r\n", "\n"), nil
}
