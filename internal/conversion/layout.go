package conversion

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"image"
	"image/draw"
	"io"
	"strings"
	"unicode"

	"github.com/signintech/gopdf"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

const (
	pageWidth  = 595.28
	pageHeight = 841.89
	margin     = 42
	maxPages   = 1000
)

type layout struct {
	ctx      context.Context
	pdf      gopdf.GoPdf
	width    float64
	height   float64
	y        float64
	fontSize float64
	widths   map[rune]float64
	warnings map[request.ConversionWarning]bool
}

func (c *Converter) newLayout(ctx context.Context, warnings map[request.ConversionWarning]bool) (*layout, error) {
	font, err := c.loadFont()
	if err != nil {
		return nil, err
	}
	l := &layout{ctx: ctx, width: pageWidth, height: pageHeight, warnings: warnings, widths: make(map[rune]float64)}
	l.pdf.Start(gopdf.Config{PageSize: gopdf.Rect{W: l.width, H: l.height}})
	l.pdf.SetCompressLevel(flate.BestSpeed)
	if err := l.pdf.AddTTFFontFromFontContainer("workbench", font); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *layout) page() error {
	if err := l.ctx.Err(); err != nil {
		return err
	}
	if l.pdf.GetNumberOfPages() >= maxPages {
		return failure.DocumentTooLarge
	}
	l.pdf.AddPageWithOption(gopdf.PageOption{PageSize: &gopdf.Rect{W: l.width, H: l.height}})
	l.y = margin
	return nil
}

func (l *layout) ensureSpace(height float64) error {
	if l.pdf.GetNumberOfPages() == 0 || l.y+height > l.height-margin {
		return l.page()
	}
	return l.ctx.Err()
}

func (l *layout) setFont(size float64) error {
	if size == l.fontSize {
		return nil
	}
	if err := l.pdf.SetFont("workbench", "", size); err != nil {
		return err
	}
	l.fontSize = size
	clear(l.widths)
	return nil
}

func (l *layout) lines(text string, size, width float64) ([]string, error) {
	if err := l.setFont(size); err != nil {
		return nil, err
	}
	if len(text) > maxText {
		return nil, failure.DocumentTooLarge
	}
	var missing bool
	text = strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if r == '\n' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		ok, _ := l.pdf.IsCurrFontContainGlyph(r)
		if !ok {
			missing = true
			return '□'
		}
		return r
	}, text)
	if missing {
		l.warnings[request.MissingGlyphs] = true
	}
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		if err := l.ctx.Err(); err != nil {
			return nil, err
		}
		if line == "" {
			lines = append(lines, "")
		}
		for len(line) > 0 {
			var measured float64
			lastSpace := -1
			end := len(line)
			for i, r := range line {
				advance, ok := l.widths[r]
				if !ok {
					var err error
					advance, err = l.pdf.MeasureTextWidth(string(r))
					if err != nil {
						return nil, err
					}
					l.widths[r] = advance
				}
				if i > 0 && measured+advance > width {
					end = i
					if lastSpace > 0 {
						end = lastSpace
					}
					break
				}
				measured += advance
				if r == ' ' {
					lastSpace = i
				}
			}
			lines = append(lines, line[:end])
			if end < len(line) {
				line = strings.TrimLeft(line[end:], " ")
				continue
			}
			line = ""
		}
		if len(lines) > maxPages*120 {
			return nil, failure.DocumentTooLarge
		}
	}
	if len(lines) == 0 {
		lines = append(lines, "")
	}
	return lines, nil
}

func (l *layout) line(text string, x, y, height float64) error {
	if text == "" {
		return nil
	}
	l.pdf.SetXY(x, y)
	return l.pdf.CellWithOption(&gopdf.Rect{H: height}, text, gopdf.CellOption{Align: gopdf.Left | gopdf.Middle})
}

func (l *layout) paragraph(text string, size, indent float64) error {
	return l.paragraphAligned(text, size, indent, "")
}

func (l *layout) paragraphAligned(text string, size, indent float64, align string) error {
	lineHeight := size * 1.45
	width := l.width - 2*margin - indent
	lines, err := l.lines(text, size, width)
	if err != nil {
		return err
	}
	for _, line := range lines {
		if err := l.ensureSpace(lineHeight); err != nil {
			return err
		}
		x := margin + indent
		if align == "center" || align == "right" {
			lineWidth, err := l.pdf.MeasureTextWidth(line)
			if err != nil {
				return err
			}
			offset := max(0, width-lineWidth)
			if align == "center" {
				offset /= 2
			}
			x += offset
		}
		if err := l.line(line, x, l.y, lineHeight); err != nil {
			return err
		}
		l.y += lineHeight
	}
	return nil
}

type localImage struct {
	image.Image
	png []byte
}

func decodeLocalImage(data []byte) (localImage, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return localImage{}, failure.InvalidImage
	}
	if cfg.Width > 16000 || cfg.Height > 16000 || cfg.Width > 16_000_000/cfg.Height {
		return localImage{}, failure.ImageTooLarge
	}
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return localImage{}, failure.InvalidImage
	}
	result := localImage{Image: img}
	if format == "png" && reusableRGBPNG(data) {
		result.png = data
	}
	return result, nil
}

// gopdf can embed the IDAT stream directly for a plain 8-bit RGB PNG.
// Its reader expects nonempty IDAT chunks and does not handle interlacing.
func reusableRGBPNG(data []byte) bool {
	const ihdrEnd = 33 // PNG signature and complete IHDR chunk.
	if len(data) < ihdrEnd || data[24] != 8 || data[25] != 2 || data[28] != 0 {
		return false
	}
	for chunks := data[ihdrEnd:]; len(chunks) >= 12; {
		if string(chunks[4:8]) == "IEND" {
			return true
		}
		n := binary.BigEndian.Uint32(chunks[:4])
		if n == 0 || n > uint32(len(chunks)-12) || string(chunks[4:8]) != "IDAT" {
			return false
		}
		chunks = chunks[12+int(n):]
	}
	return false
}

func (l *layout) picture(img localImage) error {
	bounds := img.Bounds()
	w, h := float64(bounds.Dx()), float64(bounds.Dy())
	fit := min(.75, (l.width-2*margin)/w, (l.height-2*margin)/h)
	w, h = w*fit, h*fit
	if err := l.ensureSpace(h); err != nil {
		return err
	}
	if err := l.drawImage(img, margin, l.y, &gopdf.Rect{W: w, H: h}); err != nil {
		return err
	}
	l.y += h + 6
	return nil
}

func (l *layout) drawImage(img localImage, x, y float64, rect *gopdf.Rect) error {
	if err := l.ctx.Err(); err != nil {
		return err
	}
	if img.png != nil {
		holder, err := gopdf.ImageHolderByBytes(img.png)
		if err != nil {
			return err
		}
		return l.pdf.ImageByHolder(holder, x, y, rect)
	}
	// Normalize JPEG pixels to 8-bit RGB for gopdf's PNG image path.
	switch img.Image.(type) {
	case *image.YCbCr, *image.CMYK:
		rgb := image.NewRGBA(img.Bounds())
		draw.Draw(rgb, rgb.Bounds(), img.Image, img.Bounds().Min, draw.Src)
		img.Image = rgb
	}
	return l.pdf.ImageFrom(img.Image, x, y, rect)
}

func (l *layout) write(dst io.Writer) error {
	if l.pdf.GetNumberOfPages() == 0 {
		if err := l.page(); err != nil {
			return err
		}
	}
	_, err := l.pdf.WriteTo(contextWriter{l.ctx, dst})
	return err
}

type contextWriter struct {
	ctx context.Context
	io.Writer
}

func (w contextWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.Writer.Write(p)
}
