package conversion

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/url"
	"path"
	"strings"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"golang.org/x/net/html"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func renderText(ctx context.Context, kind request.DocumentKind, archive map[string]*zip.File, data []byte, dst io.Writer, font []byte, warnings map[request.ConversionWarning]bool) error {
	l, err := newLayout(ctx, font, warnings)
	if err != nil {
		return err
	}
	switch kind {
	case request.TXT:
		err = l.plain(string(data))
	case request.Markdown:
		var markup bytes.Buffer
		if err := goldmark.New(goldmark.WithExtensions(extension.GFM)).Convert(data, &markup); err != nil {
			return err
		}
		err = l.markup(markup.Bytes(), nil)
	case request.HTML:
		if archive == nil {
			err = l.markup(data, nil)
		} else {
			data, err = readFile(ctx, archive["index.html"], maxText)
			if err == nil {
				err = l.markup(data, l.localResource(archive, "index.html"))
			}
		}
	case request.RTF:
		err = l.rtf(data)
	case request.EML:
		err = l.mail(data)
	case request.EPUB:
		err = l.epub(archive)
	default:
		return failure.UnsupportedFormat
	}
	if err != nil {
		return err
	}
	return l.write(dst)
}

func (l *layout) plain(text string) error {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	for i, segment := range strings.Split(text, "\f") {
		if i > 0 {
			if err := l.page(); err != nil {
				return err
			}
		}
		if err := l.paragraph(segment, 11, 0); err != nil {
			return err
		}
	}
	return nil
}

func attribute(node *html.Node, name string) string {
	for _, attr := range node.Attr {
		if attr.Key == name {
			return attr.Val
		}
	}
	return ""
}

func omitted(node *html.Node) bool {
	switch node.Data {
	case "head", "style", "script", "template", "noscript":
		return true
	}
	return false
}

type textPiece struct {
	data string
	img  bool
}

func (l *layout) markup(source []byte, localResource func(string) ([]byte, error)) error {
	node, err := html.Parse(contextReader{l.ctx, bytes.NewReader(source)})
	if err != nil {
		return err
	}
	rules, err := markupStyles(node, localResource)
	if err != nil {
		return err
	}
	var pieces []textPiece
	size := 11.0
	align := ""
	var flush = func() error {
		var text strings.Builder
		writeText := func() error {
			value := strings.TrimSpace(text.String())
			text.Reset()
			if value == "" {
				return nil
			}
			if err := l.paragraphAligned(value, size, 0, align); err != nil {
				return err
			}
			l.y += 5
			return nil
		}
		for _, p := range pieces {
			if !p.img {
				text.WriteString(p.data)
				continue
			}
			if err := writeText(); err != nil {
				return err
			}
			if err := l.markupImage(p.data, localResource); err != nil {
				return err
			}
		}
		pieces = pieces[:0]
		return writeText()
	}
	var visit func(*html.Node, int) error
	visit = func(node *html.Node, depth int) error {
		if depth > 256 {
			return failure.DocumentTooLarge
		}
		if err := l.ctx.Err(); err != nil {
			return err
		}
		if node.Type == html.TextNode {
			value := strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(node.Data)
			pieces = append(pieces, textPiece{data: value})
			return nil
		}
		if omitted(node) {
			return nil
		}
		style := elementStyle(node, rules)
		if style["display"] == "none" {
			return nil
		}
		if style["page-break-before"] == "always" || style["break-before"] == "page" {
			if err := flush(); err != nil {
				return err
			}
			if err := l.page(); err != nil {
				return err
			}
		}
		block, previous, previousAlign := true, size, align
		switch node.Data {
		case "h1":
			size = 23
		case "h2":
			size = 19
		case "h3", "h4", "h5", "h6":
			size = 15
		case "p", "section", "div", "article", "header", "footer", "ol", "ul", "blockquote", "figure":
		case "table":
			if err := flush(); err != nil {
				return err
			}
			return l.htmlTable(node)
		case "li":
			if err := flush(); err != nil {
				return err
			}
			pieces = append(pieces, textPiece{data: "• "})
		case "br":
			pieces = append(pieces, textPiece{data: "\n"})
			return nil
		case "img":
			pieces = append(pieces, textPiece{data: attribute(node, "src"), img: true})
			return nil
		case "pre":
			if err := flush(); err != nil {
				return err
			}
			return l.paragraph(nodeText(node), 9, 10)
		default:
			block = false
		}
		if value := style["text-align"]; value == "left" || value == "center" || value == "right" {
			align = value
		}
		if width, ok := cssPoints(style["font-size"]); ok && width >= 6 && width <= 72 {
			size = width
		}
		if block && node.Data != "li" {
			next, nextAlign := size, align
			size = previous
			align = previousAlign
			if err := flush(); err != nil {
				return err
			}
			size = next
			align = nextAlign
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := visit(child, depth+1); err != nil {
				return err
			}
		}
		if block {
			if err := flush(); err != nil {
				return err
			}
			size = previous
		}
		size, align = previous, previousAlign
		if style["page-break-after"] == "always" || style["break-after"] == "page" {
			if err := flush(); err != nil {
				return err
			}
			return l.page()
		}
		return nil
	}
	if err := visit(node, 0); err != nil {
		return err
	}
	l.warnings[request.LayoutChanged] = true
	return flush()
}

func nodeText(node *html.Node) string {
	var text strings.Builder
	var collect func(*html.Node, int)
	collect = func(node *html.Node, depth int) {
		if depth > 256 || omitted(node) {
			return
		}
		if node.Type == html.TextNode {
			text.WriteString(node.Data)
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			collect(child, depth+1)
		}
	}
	collect(node, 0)
	return text.String()
}

func (l *layout) htmlTable(table *html.Node) error {
	var rows [][]string
	var readRows func(*html.Node)
	readRows = func(node *html.Node) {
		for ch := node.FirstChild; ch != nil; ch = ch.NextSibling {
			switch ch.Data {
			case "thead", "tbody", "tfoot":
				readRows(ch)
			case "tr":
				var cells []string
				for td := ch.FirstChild; td != nil; td = td.NextSibling {
					if td.Data == "th" || td.Data == "td" {
						cells = append(cells, strings.Join(strings.Fields(nodeText(td)), " "))
					}
				}
				if len(cells) > 0 {
					rows = append(rows, cells)
				}
			}
		}
	}
	readRows(table)
	return l.textTable(rows)
}

func (l *layout) textTable(rows [][]string) error {
	var cols int
	for _, row := range rows {
		cols = max(cols, len(row))
	}
	if cols == 0 {
		return nil
	}
	if cols > 40 {
		return failure.DocumentTooLarge
	}
	w := (l.width - 2*margin) / float64(cols)
	size := min(10, (w-5)*.65)
	for _, row := range rows {
		cells := make([][]string, len(row))
		h := 0.0
		for i, cell := range row {
			lines, err := l.lines(cell, size, w-5)
			if err != nil {
				return err
			}
			cells[i] = lines
			h = max(h, 4+float64(len(lines))*1.35*size)
		}
		if h > l.height-2*margin {
			return failure.DocumentTooLarge
		}
		if err := l.ensureSpace(h); err != nil {
			return err
		}
		l.pdf.SetLineWidth(.25)
		for i, cell := range cells {
			x := margin + float64(i)*w
			l.pdf.RectFromUpperLeft(x, l.y, w, h)
			for j, line := range cell {
				if err := l.line(line, x+2, l.y+2+float64(j)*1.35*size, size*1.35); err != nil {
					return err
				}
			}
		}
		l.y += h
	}
	l.y += 5
	return nil
}

func (l *layout) markupImage(src string, localImage func(string) ([]byte, error)) error {
	var data []byte
	var err error
	if meta, content, ok := strings.Cut(src, ","); ok && strings.HasPrefix(meta, "data:image/") && strings.HasSuffix(meta, ";base64") {
		data, err = base64.StdEncoding.DecodeString(content)
	} else if localImage != nil {
		data, err = localImage(src)
	}
	if err != nil {
		return err
	}
	if data == nil {
		l.warnings[request.ExternalImages] = true
		return nil
	}
	img, err := decodeLocalImage(data)
	if err != nil {
		return err
	}
	return l.picture(img)
}

func decodeLocalImage(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, failure.InvalidImage
	}
	if cfg.Width > 16000 || cfg.Height > 16000 || cfg.Width > 16_000_000/cfg.Height {
		return nil, failure.ImageTooLarge
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, failure.InvalidImage
	}
	return img, nil
}

func (l *layout) mail(data []byte) error {
	entity, err := message.Read(bytes.NewReader(data))
	if err != nil {
		return err
	}
	for _, field := range []string{"From", "To", "Date", "Subject"} {
		value, err := entity.Header.Text(field)
		if err == nil && value != "" {
			if err := l.paragraph(field+": "+value, 11, 0); err != nil {
				return err
			}
		}
	}
	l.y += 10
	var plain, markup []byte
	if err := entity.Walk(func(level []int, part *message.Entity, err error) error {
		if err != nil {
			return err
		}
		if len(level) > 32 {
			return failure.DocumentTooLarge
		}
		kind, _, err := part.Header.ContentType()
		if err != nil {
			return err
		}
		disposition, _, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		if disposition == "attachment" {
			l.warnings[request.LayoutChanged] = true
			return nil
		}
		switch kind {
		case "text/plain":
			if plain == nil {
				plain, err = io.ReadAll(io.LimitReader(contextReader{l.ctx, part.Body}, maxText+1))
			}
		case "text/html":
			if markup == nil {
				markup, err = io.ReadAll(io.LimitReader(contextReader{l.ctx, part.Body}, maxText+1))
			}
		}
		if len(plain) > maxText || len(markup) > maxText {
			return failure.DocumentTooLarge
		}
		return err
	}); err != nil {
		return err
	}
	if plain != nil {
		return l.plain(string(plain))
	}
	if markup != nil {
		return l.markup(markup, nil)
	}
	return failure.NoText
}

func (l *layout) epub(archive map[string]*zip.File) error {
	data, err := readFile(l.ctx, archive["META-INF/container.xml"], 128<<10)
	if err != nil {
		return err
	}
	// The root path is an attribute on the selected rootfile element.
	var roots struct {
		Items []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(data, &roots); err != nil || len(roots.Items) == 0 {
		return failure.InvalidDocument
	}
	root := roots.Items[0].Path
	data, err = readFile(l.ctx, archive[root], maxText)
	if err != nil {
		return err
	}
	var book struct {
		Manifest []struct {
			ID   string `xml:"id,attr"`
			Path string `xml:"href,attr"`
		} `xml:"manifest>item"`
		Spine []struct {
			Ref string `xml:"idref,attr"`
		} `xml:"spine>itemref"`
	}
	if err := xml.Unmarshal(data, &book); err != nil || len(book.Spine) == 0 {
		return failure.InvalidDocument
	}
	items := make(map[string]string, len(book.Manifest))
	for _, item := range book.Manifest {
		items[item.ID] = item.Path
	}
	for i, chapter := range book.Spine {
		name, ok := archivePath(root, items[chapter.Ref])
		if !ok {
			return failure.InvalidDocument
		}
		content, err := readFile(l.ctx, archive[name], maxText)
		if err != nil {
			return err
		}
		if i > 0 {
			if err := l.page(); err != nil {
				return err
			}
		}
		if err := l.markup(content, l.localResource(archive, name)); err != nil {
			return err
		}
	}
	return nil
}

func (l *layout) localResource(archive map[string]*zip.File, source string) func(string) ([]byte, error) {
	return func(ref string) ([]byte, error) {
		name, ok := archivePath(source, ref)
		if !ok || archive[name] == nil {
			return nil, nil
		}
		return readFile(l.ctx, archive[name], maxText)
	}
}

func archivePath(base, ref string) (string, bool) {
	url, err := url.Parse(ref)
	if err != nil || url.IsAbs() || url.Host != "" || url.Path == "" || path.IsAbs(url.Path) {
		return "", false
	}
	name := path.Join(path.Dir(base), url.Path)
	return name, filepathInArchive(name)
}
