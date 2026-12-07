package main

import (
	"bytes"
	"io"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/request"
)

func init() {
	for id, title := range map[request.Tool]message{
		request.ConvertToPDF: locales.ConvertToPdfTitle,
		"pdf-converter":      locales.PdfConverterTitle,
		"docx-to-pdf":        locales.DocxToPdfTitle,
		"xlsx-to-pdf":        locales.XlsxToPdfTitle,
		"txt-to-pdf":         locales.TxtToPdfTitle,
		"markdown-to-pdf":    locales.MarkdownToPdfTitle,
		"webpage-to-pdf":     locales.WebpageToPdfTitle,
		"rtf-to-pdf":         locales.RtfToPdfTitle,
		"eml-to-pdf":         locales.EmlToPdfTitle,
		"epub-to-pdf":        locales.EpubToPdfTitle,
		"odt-to-pdf":         locales.OdtToPdfTitle,
		"ods-to-pdf":         locales.OdsToPdfTitle,
		"odp-to-pdf":         locales.OdpToPdfTitle,
		"odg-to-pdf":         locales.OdgToPdfTitle,
		"pptx-to-pdf":        locales.PptxToPdfTitle,
	} {
		toolCopyByID[id] = toolCopy{title, locales.ConvertToPdfDescription, lucide.FileOutput}
	}
	for id, title := range map[request.Tool]message{
		"pdf-to-html":     locales.PdfToHtmlTitle,
		"pdf-to-markdown": locales.PdfToMarkdownTitle,
		"pdf-to-rtf":      locales.PdfToRtfTitle,
		"pdf-to-epub":     locales.PdfToEpubTitle,
	} {
		toolCopyByID[id] = toolCopy{title, locales.ExportTextDocumentDescription, lucide.FileOutput}
	}
}

func (e *editor) isConversion() bool {
	_, ok := e.tool.Conversion()
	return ok
}

func (out *output) previewFile() core.File {
	file := core.File{Name: out.save.Name, Path: out.save.Path, MIME: out.save.MIME}
	if file.Path == "" {
		file.Size = int64(len(out.save.Data))
		file.Opener = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(out.save.Data)), nil }
	}
	return file
}

func (e *editor) resultWarnings() core.Node {
	cx := e.cx
	return core.Dynamic(func(*core.Scope) core.Node {
		out := e.result.Get()
		if out == nil || len(out.warnings) == 0 {
			return nil
		}
		var texts []core.Node
		for _, warning := range out.warnings {
			var message message
			switch warning {
			case request.LayoutChanged:
				message = locales.ConversionLayoutWarning
			case request.MissingFormulaResult:
				message = locales.ConversionFormulaWarning
			case request.ExternalImages:
				message = locales.ConversionImageWarning
			case request.MissingGlyphs:
				message = locales.ConversionGlyphWarning
			}
			if message != nil {
				texts = append(texts, core.Text{Class: mutedClass, ContentFunc: func() string { return message(cx) }})
			}
		}
		return core.View{Style: core.Style{Gap: 4}, Children: texts}
	})
}

func (e *editor) conversionWorkspace(compact bool) core.Node {
	cx := e.cx
	kind, _ := e.tool.Conversion()
	var controls []core.Node
	if kind == "" || kind == request.XLSX {
		controls = append(controls, e.optionText("conversion-sheet", locales.ConversionSheet, 31,
			func(o toolOptions) string { return o.sheet }, func(o *toolOptions, name string) { o.sheet = name }))
	}
	preview := emptyWorkspace(cx, locales.ConversionPreviewPrompt)
	if compact {
		return core.View{Style: fill, Children: []core.Node{
			e.documentFile(true),
			core.View{Style: core.Style{Gap: 6, Padding: core.All(10)}, Children: controls},
			core.View{Style: fill, Children: []core.Node{preview}},
			e.resultControls(true),
		}}
	}
	controls = append(controls, e.resultControls(false))
	return core.View{Style: fill, Children: []core.Node{
		e.documentFile(false),
		core.View{Style: fill.Merge(core.Style{Direction: core.Row}), Children: []core.Node{
			core.View{Style: fill, Children: []core.Node{preview}},
			core.Scroll{Class: surfaceClass + " border-l " + dividerClass,
				Style:    core.Style{Width: core.Pt(280), Padding: core.All(12), FlexShrink: core.NoShrink},
				Children: []core.Node{core.View{Style: core.Style{Gap: 10}, Children: controls}}},
		}},
	}}
}
