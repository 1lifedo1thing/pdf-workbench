package conversion

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/go-odf/odf"
	"github.com/go-richdoc/richdoc"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func renderODF(ctx context.Context, kind request.DocumentKind, src io.Reader, dst io.Writer, font []byte, warnings map[request.ConversionWarning]bool) error {
	data, err := io.ReadAll(contextReader{ctx, src})
	if err != nil {
		return err
	}
	doc, err := odf.Parse(data)
	if err != nil {
		return err
	}
	l, err := newLayout(ctx, font, warnings)
	if err != nil {
		return err
	}
	warnings[request.LayoutChanged] = true
	if kind == request.ODP {
		l.width, l.height = pageHeight, pageWidth
	}
	if err := l.odfBlocks(doc.Blocks, kind != request.ODT, 0); err != nil {
		return err
	}
	return l.write(dst)
}

func (l *layout) odfBlocks(blocks []richdoc.Block, pageOnHeading bool, indent float64) error {
	if indent > 120 {
		return failure.DocumentTooLarge
	}
	for _, block := range blocks {
		if err := l.ctx.Err(); err != nil {
			return err
		}
		switch block := block.(type) {
		case richdoc.Heading:
			if pageOnHeading && block.Level == 1 {
				if err := l.page(); err != nil {
					return err
				}
			}
			if err := l.odfParagraph(block.Inlines, float64(24-2*max(1, min(block.Level, 6))), indent); err != nil {
				return err
			}
		case richdoc.Paragraph:
			if err := l.odfParagraph(block.Inlines, 11, indent); err != nil {
				return err
			}
		case richdoc.List:
			for i, item := range block.Items {
				label := "•"
				if block.Ordered {
					label = fmt.Sprint(max(1, block.Start)+i) + "."
				}
				if len(item.Blocks) > 0 {
					if p, ok := item.Blocks[0].(richdoc.Paragraph); ok {
						inlines := append([]richdoc.Inline{richdoc.Text{Value: label + " "}}, p.Inlines...)
						if err := l.odfParagraph(inlines, 11, indent+10); err != nil {
							return err
						}
						item.Blocks = item.Blocks[1:]
					}
				}
				if err := l.odfBlocks(item.Blocks, false, indent+20); err != nil {
					return err
				}
			}
		case richdoc.BlockQuote:
			if err := l.odfBlocks(block.Blocks, false, indent+16); err != nil {
				return err
			}
		case richdoc.CodeBlock:
			if err := l.paragraph(block.Text, 9, indent); err != nil {
				return err
			}
		case richdoc.Table:
			if len(block.Caption) > 0 {
				if err := l.odfParagraph(block.Caption, 11, indent); err != nil {
					return err
				}
			}
			rows := make([][]string, 0, len(block.Rows)+1)
			addRow := func(cells []richdoc.Cell) {
				row := make([]string, len(cells))
				for i, cell := range cells {
					row[i] = richdoc.PlainText(&richdoc.Document{Blocks: cell.Content()})
				}
				rows = append(rows, row)
			}
			if len(block.Header) > 0 {
				addRow(block.Header)
			}
			for _, row := range block.Rows {
				addRow(row)
			}
			if err := l.textTable(rows); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *layout) odfParagraph(inlines []richdoc.Inline, size, indent float64) error {
	var text strings.Builder
	flush := func() error {
		if text.Len() == 0 {
			return nil
		}
		err := l.paragraph(text.String(), size, indent)
		text.Reset()
		return err
	}
	var walk func([]richdoc.Inline, int) error
	walk = func(inlines []richdoc.Inline, depth int) error {
		if depth > 256 {
			return failure.DocumentTooLarge
		}
		for _, item := range inlines {
			var children []richdoc.Inline
			switch item := item.(type) {
			case richdoc.Text:
				text.WriteString(item.Value)
			case richdoc.Code:
				text.WriteString(item.Value)
			case richdoc.LineBreak:
				text.WriteByte('\n')
			case richdoc.Emph:
				children = item.Inlines
			case richdoc.Strong:
				children = item.Inlines
			case richdoc.Strikethrough:
				children = item.Inlines
			case richdoc.Link:
				children = item.Inlines
			case richdoc.Image:
				if err := flush(); err != nil {
					return err
				}
				if err := l.markupImage(item.URL, nil); err != nil {
					return err
				}
			default:
				text.WriteString(richdoc.PlainText(&richdoc.Document{Blocks: []richdoc.Block{
					richdoc.Paragraph{Inlines: []richdoc.Inline{item}},
				}}))
			}
			if len(children) > 0 {
				if err := walk(children, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(inlines, 0); err != nil {
		return err
	}
	if err := flush(); err != nil {
		return err
	}
	l.y += 4
	return nil
}
