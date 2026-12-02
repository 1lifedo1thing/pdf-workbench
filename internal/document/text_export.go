package document

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"fmt"
	"html"
	"io"
	"strings"
	"unicode"
	"unicode/utf16"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func exportTextDocument(ctx context.Context, task request.Task, kind request.DocumentKind, dst io.Writer, module []byte) error {
	if dst == nil {
		return failure.InvalidOptions
	}
	doc, err := openPDFium(ctx, task, module)
	if err != nil {
		return err
	}
	defer doc.Close()
	if doc.PageCount() > 3000 {
		return failure.DocumentTooLarge
	}
	pages := make([]string, 0, doc.PageCount())
	var length int
	var found bool
	for page := 1; page <= doc.PageCount(); page++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		text, err := doc.Text(page)
		if err != nil {
			return err
		}
		text = strings.ReplaceAll(text, "\r\n", "\n")
		text = strings.ReplaceAll(text, "\r", "\n")
		length += len(text)
		if length > 16<<20 {
			return failure.DocumentTooLarge
		}
		pages = append(pages, text)
		found = found || strings.TrimSpace(text) != ""
		if task.Progress != nil {
			task.Progress(page, doc.PageCount())
		}
	}
	if !found {
		return failure.NoText
	}

	out := cancellableWriter{ctx, dst}
	switch kind {
	case request.HTML:
		if _, err := io.WriteString(out, "<!doctype html><html><head><meta charset=\"utf-8\"><title>PDF export</title><style>pre{white-space:pre-wrap}</style></head><body>\n"); err != nil {
			return err
		}
		for i, text := range pages {
			section := "<section>"
			if i > 0 {
				section = `<section style="break-before: page">`
			}
			if _, err := fmt.Fprintf(out, "%s<pre>%s</pre></section>\n", section, html.EscapeString(text)); err != nil {
				return err
			}
		}
		_, err := io.WriteString(out, "</body></html>\n")
		return err
	case request.Markdown:
		escape := strings.NewReplacer("\\", "\\\\", "`", "\\`", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "<", "\\<", ">", "\\>", "#", "\\#", "!", "\\!", "|", "\\|", "-", "\\-", ".", "\\.")
		for i, text := range pages {
			if i > 0 {
				if _, err := io.WriteString(out, "\n\n---\n\n"); err != nil {
					return err
				}
			}
			if _, err := escape.WriteString(out, text); err != nil {
				return err
			}
		}
		return nil
	case request.RTF:
		return writeRTF(out, pages)
	case request.EPUB:
		return writeEPUB(out, pages)
	default:
		return failure.UnsupportedFormat
	}
}

func writeRTF(dst io.Writer, pages []string) error {
	if _, err := io.WriteString(dst, "{\\rtf1\\ansi\\ansicpg1252\\uc1\n"); err != nil {
		return err
	}
	for i, page := range pages {
		var converted strings.Builder
		if i > 0 {
			converted.WriteString("\\page\n")
		}
		for _, r := range page {
			switch {
			case r == '\n':
				converted.WriteString("\\par\n")
			case r == '\t':
				converted.WriteString("\\tab ")
			case r == '\\' || r == '{' || r == '}':
				converted.WriteByte('\\')
				converted.WriteRune(r)
			case r >= ' ' && r <= '~':
				converted.WriteRune(r)
			case !unicode.IsControl(r):
				for _, code := range utf16.Encode([]rune{r}) {
					fmt.Fprintf(&converted, "\\u%d?", int16(code))
				}
			}
		}
		if _, err := io.WriteString(dst, converted.String()); err != nil {
			return err
		}
	}
	_, err := io.WriteString(dst, "}")
	return err
}

func writeEPUB(dst io.Writer, pages []string) error {
	archive := zip.NewWriter(dst)
	part, err := archive.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		return err
	}
	if _, err := io.WriteString(part, "application/epub+zip"); err != nil {
		return err
	}
	add := func(name, data string) error {
		part, err := archive.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(part, data)
		return err
	}
	if err := add("META-INF/container.xml", `<?xml version="1.0" encoding="UTF-8"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="EPUB/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`); err != nil {
		return err
	}
	var manifest, spine, nav strings.Builder
	hash := sha256.New()
	for i, text := range pages {
		name := fmt.Sprintf("page-%d.xhtml", i+1)
		id := fmt.Sprintf("p%d", i+1)
		fmt.Fprintf(&manifest, `<item id="%s" href="%s" media-type="application/xhtml+xml"/>`, id, name)
		fmt.Fprintf(&spine, `<itemref idref="%s"/>`, id)
		fmt.Fprintf(&nav, `<li><a href="%s">Page %d</a></li>`, name, i+1)
		io.WriteString(hash, text)
		text = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && r != '\n' && r != '\t' {
				return -1
			}
			return r
		}, text)
		content := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><html xmlns="http://www.w3.org/1999/xhtml" xml:lang="und"><head><title>Page %d</title><style>pre{white-space:pre-wrap}</style></head><body><pre>%s</pre></body></html>`, i+1, html.EscapeString(text))
		if err := add("EPUB/"+name, content); err != nil {
			return err
		}
	}
	content := `<?xml version="1.0" encoding="UTF-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="und"><head><title>Contents</title></head><body><nav epub:type="toc"><h1>Contents</h1><ol>` + nav.String() + `</ol></nav></body></html>`
	if err := add("EPUB/nav.xhtml", content); err != nil {
		return err
	}
	book := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="uid">urn:sha256:%x</dc:identifier><dc:title>PDF export</dc:title><dc:language>und</dc:language><meta property="dcterms:modified">1980-01-01T00:00:00Z</meta></metadata><manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>%s</manifest><spine>%s</spine></package>`, hash.Sum(nil), manifest.String(), spine.String())
	if err := add("EPUB/book.opf", book); err != nil {
		return err
	}
	return archive.Close()
}
