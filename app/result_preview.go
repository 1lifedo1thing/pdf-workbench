package main

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func (e *editor) previewsOutput() bool {
	_, importImage := e.tool.ImageImportKind()
	_, exportImage := e.tool.ImageExportKind()
	_, exportText := e.tool.TextExportKind()
	return e.isConversion() || importImage || exportImage || exportText || e.tool == request.PDFToText
}

func (e *editor) loadResultPreview(out *output) {
	if prior := e.resultPreview.GetUntracked(); prior != nil {
		prior.stop()
	}
	e.resultPreview.Set(newPreviewSession(e, out.previewFile(), out))
	e.showResult.Set(true)
}

func (e *editor) resultWorkspace(compact bool) core.Node {
	cx := e.cx
	back := e.editButton(locales.BackToInput, func() { e.showResult.Set(false) })
	back.TestID = "back-to-input"
	title := core.View{Class: surfaceClass + " border-b " + dividerClass,
		Style: actionRow.Merge(core.Style{Padding: core.Symmetric(6, 10)}), Children: []core.Node{
			back,
			core.Text{ContentFunc: func() string { return locales.ResultPreview(cx) }, Style: core.Style{FontWeight: core.FontWeightBold}},
		}}
	preview := core.Dynamic(func(scope *core.Scope) core.Node {
		session := e.resultPreview.Get()
		if session == nil {
			return nil
		}
		if !session.ready.Get() {
			return e.previewStatus(session)
		}
		return e.documentPreview(scope, session)
	})
	if compact {
		return core.View{Style: fill, Children: []core.Node{title, e.resultWarnings(), preview, e.resultControls(true)}}
	}
	panel := core.Scroll{Class: surfaceClass + " border-l " + dividerClass,
		Style: core.Style{Width: core.Pt(280), Padding: core.All(12), FlexShrink: 0}, Children: []core.Node{
			core.View{Style: core.Style{Gap: 10}, Children: []core.Node{e.resultWarnings(), e.resultControls(false)}},
		}}
	return core.View{Style: fill, Children: []core.Node{
		title, core.View{Style: fill.Merge(core.Style{Direction: core.Row}), Children: []core.Node{preview, panel}},
	}}
}

func openResultPreview(ctx context.Context, e *editor, out *output) (previewSource, int, error) {
	file := out.previewFile()
	if _, imageExport := e.tool.ImageExportKind(); imageExport {
		return openImageResult(ctx, out)
	}
	if file.MIME == "application/pdf" {
		return openPreview(ctx, file)
	}
	tool := request.ConvertToPDF
	switch e.tool {
	case request.PDFToText:
		tool = "txt-to-pdf"
	case "pdf-to-markdown":
		tool = "markdown-to-pdf"
	}
	pdf, err := generate(ctx, ctx, e.cache, []core.File{file}, request.Task{
		Tool: tool, Conversion: &request.Conversion{Name: file.Name},
	})
	if err != nil {
		return nil, 0, err
	}
	source, count, err := openPreview(ctx, pdf.previewFile())
	if err != nil {
		pdf.discard()
		return nil, 0, err
	}
	return &convertedResultPreview{previewSource: source, pdf: pdf}, count, nil
}

type convertedResultPreview struct {
	previewSource
	pdf *output
}

func (p *convertedResultPreview) Close() {
	p.previewSource.Close()
	p.pdf.discard()
}

type resultImagePreview struct {
	ctx     context.Context
	source  io.ReaderAt
	close   func()
	size    int64
	entries []*zip.File
}

func openImageResult(ctx context.Context, out *output) (previewSource, int, error) {
	p := &resultImagePreview{ctx: ctx, source: bytes.NewReader(out.save.Data), size: int64(len(out.save.Data)), close: func() {}}
	if out.save.Path != "" {
		file, err := os.Open(out.save.Path)
		if err != nil {
			return nil, 0, err
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return nil, 0, err
		}
		p.source, p.size, p.close = file, info.Size(), func() { file.Close() }
	}
	if out.save.MIME != "application/zip" {
		return p, 1, nil
	}
	archive, err := zip.NewReader(p.source, p.size)
	if err != nil || len(archive.File) == 0 {
		p.Close()
		return nil, 0, failure.InvalidImage
	}
	p.entries = archive.File
	return p, len(p.entries), nil
}

func (p *resultImagePreview) Render(page, side int, _ bool) ([]byte, core.Size, error) {
	var file core.File
	if err := p.ctx.Err(); err != nil {
		return nil, core.Size{}, err
	}
	if len(p.entries) == 0 {
		if page != 1 {
			return nil, core.Size{}, failure.InvalidOptions
		}
		file.Size = p.size
		file.Opener = func() (io.ReadCloser, error) { return io.NopCloser(io.NewSectionReader(p.source, 0, p.size)), nil }
	} else {
		if page < 1 || page > len(p.entries) {
			return nil, core.Size{}, failure.InvalidOptions
		}
		entry := p.entries[page-1]
		file.Name, file.Size = entry.Name, int64(entry.UncompressedSize64)
		file.Opener = entry.Open
	}
	data, err := renderResultImage(p.ctx, file, side)
	return data, core.Size{}, err
}

func (p *resultImagePreview) Close() { p.close() }
