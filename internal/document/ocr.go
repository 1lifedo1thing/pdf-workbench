package document

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"image"
	"image/draw"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
	"pdfworkbench/internal/ocr"
)

type recognizedWord struct {
	x, y, w, h int
	text       string
	confidence *uint8
}

func recognizePDF(ctx context.Context, task request.Task, dst io.Writer, module []byte) error {
	switch task.OCRLanguage {
	case "chi_sim+eng", "chi_sim", "eng":
	default:
		return failure.InvalidOptions
	}
	doc, err := openPDFium(ctx, task, module)
	if err != nil {
		return err
	}
	defer doc.Close()
	pages, err := targetPages(task.Pages, doc.PageCount())
	if err != nil {
		return err
	}
	conf := model.NewDefaultConfiguration()
	conf.Offline, conf.PreserveInfoDict = true, true

	// PDFium uses the reader while pdfcpu parses and then holds the page tree.
	// Each engine performs its own reads sequentially within this task.
	if err := rewindInputs(ctx, task.Inputs); err != nil {
		return err
	}
	src, err := api.ReadAndValidate(ctx, task.Inputs[0], conf)
	if err != nil {
		return fmt.Errorf("%w: %w", failure.InvalidPDF, err)
	}
	if src.Encrypt != nil || src.PageCount != doc.PageCount() {
		return failure.InvalidPDF
	}

	var engine ocr.Engine
	defer func() {
		if engine != nil {
			engine.Close()
		}
	}()
	var grayscale []byte
	done := 0
	for i, page := range pages {
		if err := ctx.Err(); err != nil {
			return err
		}
		text, err := doc.Text(page)
		if err != nil {
			return err
		}
		if strings.TrimSpace(text) == "" || len(task.Pages) != 0 {
			if engine == nil {
				engine, err = ocr.Open(ctx, task.OCRLanguage)
				if err != nil {
					return fmt.Errorf("%w: %w", failure.OCRUnavailable, err)
				}
			}
			const dpi = 200
			err = doc.WithPixels(ctx, page, dpi, func(pixels image.Image) error {
				bounds := pixels.Bounds()
				width, height := bounds.Dx(), bounds.Dy()
				length := width * height
				if cap(grayscale) < length {
					grayscale = make([]byte, length)
				}
				grayscale = grayscale[:length]
				gray := &image.Gray{Pix: grayscale, Stride: width, Rect: image.Rect(0, 0, width, height)}
				draw.Draw(gray, gray.Bounds(), pixels, bounds.Min, draw.Src)
				recognized, err := ocr.RecognizeBest(ctx, engine, gray, dpi)
				if err != nil {
					return err
				}
				words := readPageOCRWords(recognized, bounds.Dx(), bounds.Dy())
				if len(words) == 0 {
					return nil
				}
				done++
				return addSearchableLayer(ctx, src, page, bounds.Dx(), bounds.Dy(), words)
			})
			if err != nil {
				return err
			}
		}
		if task.Progress != nil {
			task.Progress(i+1, len(pages))
		}
	}
	if done == 0 {
		return failure.OCRNoResult
	}
	return api.Write(ctx, src, dst, conf)
}

func readPageOCRWords(recognized ocr.Recognition, width, height int) []recognizedWord {
	words := readOCRWords(recognized.TSV, width, height)
	mapped := words[:0]
	for _, word := range words {
		box := recognized.SourceBounds(image.Rect(word.x, word.y, word.x+word.w, word.y+word.h))
		if !box.Empty() {
			word.x, word.y, word.w, word.h = box.Min.X, box.Min.Y, box.Dx(), box.Dy()
			mapped = append(mapped, word)
		}
	}
	return mapped
}

func readOCRWords(tsv string, width, height int) []recognizedWord {
	var words []recognizedWord
	var previousLine string
	for line := range strings.SplitSeq(tsv, "\n") {
		cells := strings.SplitN(line, "\t", 12)
		if len(cells) != 12 || cells[0] != "5" {
			continue
		}
		x, errX := strconv.Atoi(cells[6])
		y, errY := strconv.Atoi(cells[7])
		w, errW := strconv.Atoi(cells[8])
		h, errH := strconv.Atoi(cells[9])
		text := strings.TrimSpace(cells[11])
		if errX != nil || errY != nil || errW != nil || errH != nil || text == "" || x < 0 || y < 0 ||
			w < 1 || h < 1 || x >= width || y >= height || w > width-x || h > height-y {
			continue
		}
		lineKey := strings.Join(cells[1:5], "/")
		var confidence *uint8
		if score, err := strconv.ParseFloat(cells[10], 32); err == nil && score >= 0 && score <= 100 {
			value := uint8(score)
			confidence = &value
		}
		if len(words) > 0 && lineKey == previousLine {
			previous := &words[len(words)-1]
			gap := x - previous.x - previous.w
			if gap >= -2 && gap < max(previous.h, h)*2/3 && hanText(previous.text) && hanText(text) {
				bottom := max(previous.y+previous.h, y+h)
				previous.y = min(previous.y, y)
				previous.h = bottom - previous.y
				previous.w = x + w - previous.x
				previous.text += text
				if confidence != nil && (previous.confidence == nil || *confidence < *previous.confidence) {
					previous.confidence = confidence
				}
				continue
			}
		}
		words = append(words, recognizedWord{x: x, y: y, w: w, h: h, text: text, confidence: confidence})
		previousLine = lineKey
	}
	return words
}

func hanText(text string) bool {
	for _, ch := range text {
		if !unicode.Is(unicode.Han, ch) {
			return false
		}
	}
	return true
}

type textCode struct {
	group int
	code  byte
}

func addSearchableLayer(ctx context.Context, doc *model.Context, page, width, height int, words []recognizedWord) error {
	dict, _, attrs, err := doc.PageDict(ctx, page, false)
	if err != nil {
		return err
	}
	resources := types.NewDict()
	if attrs.Resources != nil {
		resources = attrs.Resources.Clone().(types.Dict)
	}
	fonts := types.NewDict()
	if ref, ok := resources.Find("Font"); ok {
		existing, err := doc.DereferenceDict(ref)
		if err != nil {
			return err
		}
		if existing != nil {
			fonts = existing.Clone().(types.Dict)
		}
	}
	resources.Update("Font", fonts)
	dict.Update("Resources", resources)

	const glyphsPerFont = 240
	codes := make(map[rune]textCode)
	var glyphs []rune
	for _, word := range words {
		for _, ch := range word.text {
			if _, ok := codes[ch]; !ok {
				codes[ch] = textCode{group: len(glyphs) / glyphsPerFont, code: byte(len(glyphs)%glyphsPerFont + 1)}
				glyphs = append(glyphs, ch)
			}
		}
	}
	proc, err := newPDFStream(doc, []byte("1000 0 0 0 1000 1000 d1\n"))
	if err != nil {
		return err
	}
	var names []string
	var candidate int
	for start := 0; start < len(glyphs); start += glyphsPerFont {
		if err := ctx.Err(); err != nil {
			return err
		}
		var name string
		for {
			candidate++
			name = fmt.Sprintf("OC%d", candidate)
			if _, exists := fonts.Find(name); !exists {
				break
			}
		}
		ref, err := invisibleFont(doc, glyphs[start:min(start+glyphsPerFont, len(glyphs))], proc)
		if err != nil {
			return err
		}
		fonts.Update(name, ref)
		names = append(names, name)
	}

	box := visibleBox(attrs)
	rotation := (attrs.Rotate%360 + 360) % 360
	pageWidth, pageHeight := box.Width(), box.Height()
	if rotation == 90 || rotation == 270 {
		pageWidth, pageHeight = pageHeight, pageWidth
	}
	var stream bytes.Buffer
	stream.WriteString("q\nBT\n3 Tr\n")
	for _, word := range words {
		chars := []rune(word.text)
		size := float64(word.h) * pageHeight / float64(height)
		advance := float64(word.w) * pageWidth / float64(width) / float64(len(chars))
		x := float64(word.x) * pageWidth / float64(width)
		y := float64(word.y)*pageHeight/float64(height) + .85*size
		for i := 0; i < len(chars); {
			group := codes[chars[i]].group
			var encoded []byte
			for j := i; j < len(chars) && codes[chars[j]].group == group; j++ {
				encoded = append(encoded, codes[chars[j]].code)
			}
			px, py, a, b := ocrOrigin(box, rotation, x+float64(i)*advance, y)
			fmt.Fprintf(&stream, "/%s %.5f Tf %.5f Tz %d %d %d %d %.5f %.5f Tm <%x> Tj\n",
				names[group], size, 100*advance/size, a, b, -b, a, px, py, encoded)
			i += len(encoded)
		}
	}
	stream.WriteString("ET\nQ\n")
	ref, err := newPDFStream(doc, stream.Bytes())
	if err != nil {
		return err
	}
	contents := types.Array{ref}
	if existing, ok := dict.Find("Contents"); ok {
		obj, err := doc.Dereference(existing)
		if err != nil {
			return err
		}
		switch v := obj.(type) {
		case types.Array:
			contents = append(contents, v...)
		case types.StreamDict:
			contents = append(contents, existing)
		case nil:
		default:
			return failure.InvalidPDF
		}
	}
	dict.Update("Contents", contents)
	return nil
}

func ocrOrigin(box types.Rectangle, rotation int, x, y float64) (float64, float64, int, int) {
	switch rotation {
	case 90:
		return box.LL.X + y, box.LL.Y + x, 0, 1
	case 180:
		return box.UR.X - x, box.LL.Y + y, -1, 0
	case 270:
		return box.UR.X - y, box.UR.Y - x, 0, -1
	default:
		return box.LL.X + x, box.UR.Y - y, 1, 0
	}
}

func invisibleFont(doc *model.Context, glyphs []rune, proc types.IndirectRef) (types.IndirectRef, error) {
	charProcs, widths, differences := types.NewDict(), types.Array{}, types.Array{types.Integer(1)}
	var mapping bytes.Buffer
	mapping.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n/CMapName /OCRUnicode def\n/CMapType 2 def\n1 begincodespacerange\n<01> <F0>\nendcodespacerange\n")
	for first := 0; first < len(glyphs); first += 100 {
		last := min(first+100, len(glyphs))
		fmt.Fprintf(&mapping, "%d beginbfchar\n", last-first)
		for i := first; i < last; i++ {
			code := i + 1
			name := fmt.Sprintf("g%02x", code)
			differences = append(differences, types.Name(name))
			widths = append(widths, types.Integer(1000))
			charProcs.Update(name, proc)
			units := utf16.Encode([]rune{glyphs[i]})
			raw := make([]byte, 0, len(units)*2)
			for _, u := range units {
				raw = append(raw, byte(u>>8), byte(u))
			}
			fmt.Fprintf(&mapping, "<%02X> <%s>\n", code, hex.EncodeToString(raw))
		}
		mapping.WriteString("endbfchar\n")
	}
	mapping.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	unicodeRef, err := newPDFStream(doc, mapping.Bytes())
	if err != nil {
		return types.IndirectRef{}, err
	}
	font := types.Dict{
		"Type": types.Name("Font"), "Subtype": types.Name("Type3"),
		"FontBBox":   types.NewIntegerArray(0, 0, 1000, 1000),
		"FontMatrix": types.NewNumberArray(.001, 0, 0, .001, 0, 0),
		"CharProcs":  charProcs,
		"Encoding":   types.Dict{"Type": types.Name("Encoding"), "Differences": differences},
		"FirstChar":  types.Integer(1), "LastChar": types.Integer(len(glyphs)), "Widths": widths,
		"Resources": types.NewDict(), "ToUnicode": unicodeRef,
	}
	ref, err := doc.IndRefForNewObject(font)
	if err != nil {
		return types.IndirectRef{}, err
	}
	return *ref, nil
}

func newPDFStream(doc *model.Context, data []byte) (types.IndirectRef, error) {
	stream, err := doc.NewStreamDictForBuf(data)
	if err != nil {
		return types.IndirectRef{}, err
	}
	if err := stream.Encode(); err != nil {
		return types.IndirectRef{}, err
	}
	ref, err := doc.IndRefForNewObject(*stream)
	if err != nil {
		return types.IndirectRef{}, err
	}
	return *ref, nil
}
