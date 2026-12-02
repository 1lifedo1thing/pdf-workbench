package conversion

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"

	"github.com/signintech/gopdf"
	"github.com/triadmoko/office/pptx"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

const emuPerPoint = 12700

type pointEMU struct {
	X int64 `xml:"x,attr"`
	Y int64 `xml:"y,attr"`
}

type sizeEMU struct {
	Width  int64 `xml:"cx,attr"`
	Height int64 `xml:"cy,attr"`
}

type pptTransform struct {
	Offset pointEMU `xml:"off"`
	Extent sizeEMU  `xml:"ext"`
	Rotate int      `xml:"rot,attr"`
}

type pptColor struct {
	RGB struct {
		Value string `xml:"val,attr"`
	} `xml:"srgbClr"`
}

type pptRun struct {
	Text       string `xml:"t"`
	Properties struct {
		Size int `xml:"sz,attr"`
	} `xml:"rPr"`
}

type pptParagraph struct {
	Runs []pptRun `xml:"r"`
}

type pptShape struct {
	Transform pptTransform `xml:"spPr>xfrm"`
	Geometry  struct {
		Form string `xml:"prst,attr"`
	} `xml:"spPr>prstGeom"`
	Fill  pptColor `xml:"spPr>solidFill"`
	Image struct {
		ID string `xml:"embed,attr"`
	} `xml:"blipFill>blip"`
	Lines []pptParagraph `xml:"txBody>p"`
}

type relatedParts struct {
	Items []struct {
		ID   string `xml:"Id,attr"`
		Path string `xml:"Target,attr"`
		Mode string `xml:"TargetMode,attr"`
	} `xml:"Relationship"`
}

func packageRelationships(ctx context.Context, files map[string]*zip.File, source string) (map[string]string, error) {
	name := path.Join(path.Dir(source), "_rels", path.Base(source)+".rels")
	if files[name] == nil {
		return nil, nil
	}
	data, err := readFile(ctx, files[name], maxText)
	if err != nil {
		return nil, err
	}
	var rels relatedParts
	if err := xml.Unmarshal(data, &rels); err != nil {
		return nil, err
	}
	targets := make(map[string]string, len(rels.Items))
	for _, rel := range rels.Items {
		if strings.EqualFold(rel.Mode, "external") {
			continue
		}
		target, ok := archivePath(source, rel.Path)
		if abs, found := strings.CutPrefix(rel.Path, "/"); found && filepathInArchive(abs) {
			target, ok = abs, true
		}
		if ok {
			targets[rel.ID] = target
		}
	}
	return targets, nil
}

func relatedID(attrs []xml.Attr) string {
	for _, attr := range attrs {
		if attr.Name.Local == "id" && strings.HasSuffix(attr.Name.Space, "/relationships") {
			return attr.Value
		}
	}
	return ""
}

func renderPPTX(ctx context.Context, src io.ReaderAt, size int64, files map[string]*zip.File, dst io.Writer, font []byte, progress func(int, int), warnings map[request.ConversionWarning]bool) error {
	presentation, err := pptx.Open(src, size)
	if err != nil {
		return err
	}
	main := strings.TrimPrefix(presentation.MainPart(), "/")
	data, err := readFile(ctx, files[main], maxText)
	if err != nil {
		return err
	}
	var deck struct {
		Size   sizeEMU `xml:"sldSz"`
		Slides []struct {
			Attributes []xml.Attr `xml:",any,attr"`
		} `xml:"sldIdLst>sldId"`
	}
	if err := xml.Unmarshal(data, &deck); err != nil || len(deck.Slides) == 0 {
		return failure.InvalidDocument
	}
	if len(deck.Slides) > maxPages {
		return failure.DocumentTooLarge
	}
	targets, err := packageRelationships(ctx, files, main)
	if err != nil {
		return err
	}
	l, err := newLayout(ctx, font, warnings)
	if err != nil {
		return err
	}
	l.width, l.height = float64(deck.Size.Width)/emuPerPoint, float64(deck.Size.Height)/emuPerPoint
	if l.width < 36 || l.width > 3000 || l.height < 36 || l.height > 3000 {
		return failure.InvalidDocument
	}
	warnings[request.LayoutChanged] = true
	for i, item := range deck.Slides {
		name := targets[relatedID(item.Attributes)]
		if err := l.pptSlide(files, name); err != nil {
			return fmt.Errorf("slide %d: %w", i+1, err)
		}
		if progress != nil {
			progress(i+1, len(deck.Slides))
		}
	}
	return l.write(dst)
}

func (l *layout) pptSlide(files map[string]*zip.File, name string) error {
	content, err := readFile(l.ctx, files[name], 16<<20)
	if err != nil {
		return err
	}
	targets, err := packageRelationships(l.ctx, files, name)
	if err != nil {
		return err
	}
	if err := l.page(); err != nil {
		return err
	}
	// Decode the shape tree separately to preserve mixed shape and image order.
	var slide struct {
		Background pptColor `xml:"cSld>bg>bgPr>solidFill"`
		Tree       struct {
			Body []byte `xml:",innerxml"`
		} `xml:"cSld>spTree"`
	}
	if err := xml.Unmarshal(content, &slide); err != nil {
		return err
	}
	if r, g, b, ok := rgbColor(slide.Background.RGB.Value); ok {
		l.pdf.SetFillColor(r, g, b)
		l.pdf.RectFromUpperLeftWithStyle(0, 0, l.width, l.height, "F")
	}
	decoder := xml.NewDecoder(bytes.NewReader(slide.Tree.Body))
	fallbackY := l.height * .09
	for {
		if err := l.ctx.Err(); err != nil {
			return err
		}
		tok, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		element, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch element.Name.Local {
		case "sp", "pic", "cxnSp":
			var shape pptShape
			if err := decoder.DecodeElement(&shape, &element); err != nil {
				return err
			}
			if err := l.pptElement(shape, targets, files, &fallbackY); err != nil {
				return err
			}
		default:
			if err := decoder.Skip(); err != nil {
				return err
			}
		}
	}
}

func rgbColor(raw string) (uint8, uint8, uint8, bool) {
	value, err := strconv.ParseUint(raw, 16, 24)
	return uint8(value >> 16), uint8(value >> 8), uint8(value), len(raw) == 6 && err == nil
}

func (l *layout) pptElement(shape pptShape, targets map[string]string, files map[string]*zip.File, fallbackY *float64) error {
	coords := shape.Transform
	x, y := float64(coords.Offset.X)/emuPerPoint, float64(coords.Offset.Y)/emuPerPoint
	w, h := float64(coords.Extent.Width)/emuPerPoint, float64(coords.Extent.Height)/emuPerPoint
	if math.Abs(x) > 6000 || math.Abs(y) > 6000 || w > 6000 || h > 6000 {
		return failure.InvalidDocument
	}
	if w <= 0 || h <= 0 {
		x, y, w, h = .08*l.width, *fallbackY, .84*l.width, max(25, .16*l.height)
		*fallbackY += h
	}
	if shape.Image.ID != "" {
		file := files[targets[shape.Image.ID]]
		if file == nil {
			l.warnings[request.ExternalImages] = true
			return nil
		}
		data, err := readFile(l.ctx, file, 32<<20)
		if err != nil {
			return err
		}
		img, err := decodeLocalImage(data)
		if errors.Is(err, failure.InvalidImage) {
			return nil // The result already carries a layout warning.
		}
		if err != nil {
			return err
		}
		return l.pdf.ImageFrom(img, x, y, &gopdf.Rect{W: w, H: h})
	}
	r, g, b, solid := rgbColor(shape.Fill.RGB.Value)
	if solid {
		l.pdf.SetFillColor(r, g, b)
	}
	switch shape.Geometry.Form {
	case "rect", "roundRect":
		if solid {
			l.pdf.RectFromUpperLeftWithStyle(x, y, w, h, "F")
		}
	case "ellipse":
		if solid {
			l.pdf.SetStrokeColor(r, g, b)
			l.pdf.Oval(x, y, x+w, y+h)
			l.pdf.SetStrokeColor(0, 0, 0)
		}
	case "line":
		l.pdf.Line(x, y, x+w, y+h)
	case "triangle":
		if solid {
			l.pdf.Polygon([]gopdf.Point{{X: x + w/2, Y: y}, {X: x + w, Y: y + h}, {X: x, Y: y + h}}, "F")
		}
	}
	top := y + 2
	for _, paragraph := range shape.Lines {
		var text strings.Builder
		size := 20.0
		for i, run := range paragraph.Runs {
			if i == 0 && run.Properties.Size > 0 {
				size = max(4, min(200, float64(run.Properties.Size)/100))
			}
			text.WriteString(run.Text)
		}
		if w <= 8 {
			continue
		}
		lines, err := l.lines(text.String(), size, w-8)
		if err != nil {
			return err
		}
		lineHeight := size * 1.25
		for _, line := range lines {
			if top+lineHeight > y+h {
				break
			}
			if err := l.line(line, x+4, top, lineHeight); err != nil {
				return err
			}
			top += lineHeight
		}
	}
	return nil
}
