//go:build js && wasm

package document

import (
	"context"
	"encoding/json"
	"image"
	"io"
	"syscall/js"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
	"pdfworkbench/internal/preview"
)

type browserContent struct {
	pdf           js.Value
	count         int
	pixels        []byte
	closeDocument bool
}

func openContentDocument(ctx context.Context, src io.ReadSeeker, size int64, module []byte) (_ contentDocument, err error) {
	defer catchBrowserPDF(&err)
	content := js.Global().Get("pdfContent")
	if content.IsUndefined() {
		return preview.OpenForExport(ctx, src, size, module)
	}
	pdf := content.Get("pdf")
	if count := content.Get("count"); !count.IsUndefined() {
		return &browserContent{pdf: pdf, count: count.Int()}, nil
	}
	// A batch reuses PDFium while transferring one input document at a time.
	if size <= 0 || size > 0xffffffff {
		return nil, failure.InvalidPDF
	}
	input := js.Global().Get("Uint8Array").New(size)
	chunk := make([]byte, 64<<10)
	for offset := int64(0); offset < size; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		part := chunk[:min(int64(len(chunk)), size-offset)]
		if _, err := io.ReadFull(src, part); err != nil {
			return nil, failure.ReadInput
		}
		end := offset + int64(len(part))
		js.CopyBytesToJS(input.Call("subarray", offset, end), part)
		offset = end
	}
	count := pdf.Call("open", input.Get("buffer")).Int()
	if count == 0 {
		pdf.Call("close")
		return nil, failure.InvalidPDF
	}
	return &browserContent{pdf: pdf, count: count, closeDocument: true}, nil
}

func (d *browserContent) PageCount() int { return d.count }

func (d *browserContent) Close() {
	if d.closeDocument {
		d.pdf.Call("close")
	}
}

func (d *browserContent) PageSize(page int) (width, height float64, err error) {
	defer catchBrowserPDF(&err)
	value := d.pdf.Call("pageSize", page)
	return value.Get("width").Float(), value.Get("height").Float(), nil
}

func (d *browserContent) Text(page int) (text string, err error) {
	defer catchBrowserPDF(&err)
	return d.pdf.Call("text", page).String(), nil
}

func (d *browserContent) TextBoxes(ctx context.Context, page int) (boxes []request.TextBox, err error) {
	defer catchBrowserPDF(&err)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	err = json.Unmarshal([]byte(d.pdf.Call("textBoxes", page).String()), &boxes)
	return boxes, err
}

func (d *browserContent) WithPixels(ctx context.Context, page, dpi int, use func(image.Image) error) (err error) {
	defer catchBrowserPDF(&err)
	if err := ctx.Err(); err != nil {
		return err
	}
	var rendered *image.RGBA
	receive := js.FuncOf(func(_ js.Value, args []js.Value) any {
		width, height := args[1].Int(), args[2].Int()
		length := width * height * 4
		if cap(d.pixels) < length {
			d.pixels = make([]byte, length)
		}
		d.pixels = d.pixels[:length]
		if js.CopyBytesToGo(d.pixels, args[0]) != length {
			return nil
		}
		if args[3].Truthy() {
			for i := 0; i < length; i += 4 {
				alpha := int(d.pixels[i+3])
				if alpha == 255 {
					continue
				}
				for channel := 0; channel < 3; channel++ {
					d.pixels[i+channel] = byte((int(d.pixels[i+channel])*alpha + 255*(255-alpha) + 127) / 255)
				}
				d.pixels[i+3] = 255
			}
		}
		rendered = &image.RGBA{Pix: d.pixels, Stride: width * 4, Rect: image.Rect(0, 0, width, height)}
		return nil
	})
	defer receive.Release()
	d.pdf.Call("pixels", page, dpi, receive)
	if rendered == nil {
		return failure.Processing
	}
	return use(rendered)
}

func catchBrowserPDF(err *error) {
	if cause := recover(); cause != nil {
		if thrown, ok := cause.(js.Error); ok {
			if code := thrown.Get("code"); code.Type() == js.TypeString {
				*err = failure.Code(code.String())
			} else {
				*err = thrown
			}
			return
		}
		panic(cause)
	}
}
