package preview

import (
	"context"
	"unicode"
	"unicode/utf8"

	"github.com/klippa-app/go-pdfium/requests"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func (d *Document) TextBoxes(ctx context.Context, page int) ([]request.TextBox, error) {
	if page < 1 || page > d.Pages {
		return nil, failure.InvalidOptions
	}
	p := requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: page - 1}}
	textPage, err := d.pdf.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: p})
	if err != nil {
		return nil, err
	}
	defer d.pdf.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: textPage.TextPage})
	count, err := d.pdf.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: textPage.TextPage})
	if err != nil || count.Count <= 0 {
		return nil, err
	}
	if count.Count > 200_000 {
		return nil, failure.DocumentTooLarge
	}

	// Sample the display transform once. PDFium accounts for the crop box,
	// page origin and intrinsic rotation in the same way as the renderer.
	const device = 1_000_000
	const sample = 256
	point := func(x, y float64) (float64, float64, error) {
		pt, err := d.pdf.FPDF_PageToDevice(&requests.FPDF_PageToDevice{
			Page: p, SizeX: device, SizeY: device, PageX: x, PageY: y,
		})
		if err != nil {
			return 0, 0, err
		}
		return float64(pt.DeviceX) / device, float64(pt.DeviceY) / device, nil
	}
	x0, y0, err := point(0, 0)
	if err != nil {
		return nil, err
	}
	xx, xy, err := point(sample, 0)
	if err != nil {
		return nil, err
	}
	yx, yy, err := point(0, sample)
	if err != nil {
		return nil, err
	}
	transform := func(x, y float64) (float64, float64) {
		return x0 + (x*(xx-x0)+y*(yx-x0))/sample, y0 + (x*(xy-y0)+y*(yy-y0))/sample
	}

	boxes := make([]request.TextBox, 0, count.Count)
	wordStart := false
	for i := range count.Count {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		value, err := d.pdf.FPDFText_GetUnicode(&requests.FPDFText_GetUnicode{TextPage: textPage.TextPage, Index: i})
		if err != nil {
			return nil, err
		}
		ch := rune(value.Unicode)
		if unicode.IsSpace(ch) {
			wordStart = true
			continue
		}
		if ch == 0 || ch == utf8.RuneError || !utf8.ValidRune(ch) || unicode.IsControl(ch) {
			continue
		}
		box, err := d.pdf.FPDFText_GetCharBox(&requests.FPDFText_GetCharBox{TextPage: textPage.TextPage, Index: i})
		if err != nil {
			continue
		}
		x1, y1 := transform(box.Left, box.Top)
		x2, y2 := transform(box.Right, box.Bottom)
		if x1 != x2 && y1 != y2 {
			boxes = append(boxes, request.TextBox{Text: string(ch), Left: min(x1, x2), Top: min(y1, y2), Right: max(x1, x2), Bottom: max(y1, y2), WordStart: wordStart})
			wordStart = false
		}
	}
	return boxes, nil
}
