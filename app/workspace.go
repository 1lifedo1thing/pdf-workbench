package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/limits"
	"pdfworkbench/internal/document/request"
)

func (e *editor) workspace(compact bool, openPreview func()) core.Node {
	cx := e.cx
	hasFiles := core.NewMemo(cx, func() bool {
		return len(e.files.Get()) > 0 || e.tool == request.SearchPDF && len(e.analysis.Get().search) > 0
	})
	return core.Dynamic(func(_ *core.Scope) core.Node {
		var content core.Node
		switch {
		case !hasFiles.Get():
			content = e.fileIntake(compact)
		case e.tool == request.PDFToExcel && e.showResult.Get() && e.tables.Get() != nil:
			content = e.tableWorkspace(compact, openPreview)
		case e.showResult.Get() && e.resultPreview.Get() != nil:
			content = e.resultWorkspace(compact)
		case e.isConversion():
			content = e.conversionWorkspace(compact)
		case e.standaloneUtility():
			content = e.utilityWorkspace(compact)
		case compact && e.tool == request.SearchPDF:
			content = core.View{Style: fill, Children: []core.Node{e.documentFile(true), core.Scroll{Style: fill.Merge(core.Style{Padding: core.All(12)}), Children: []core.Node{e.searchPanel(openPreview)}}}}
		case e.isImageImport():
			content = e.imageWorkspace(compact)
		case e.tool == request.MergePDF:
			content = e.fileQueue(compact, openPreview)
			if compact {
				content = core.View{Style: fill, Children: []core.Node{content, e.resultControls(true)}}
			} else {
				content = core.View{Style: fill.Merge(core.Style{Direction: core.Row}), Children: []core.Node{content, e.documentPane(), e.inspector()}}
			}
		case compact:
			content = e.compactDocument(openPreview)
		default:
			content = core.View{Style: fill.Merge(core.Style{Direction: core.Row}), Children: []core.Node{
				e.pagePane(), e.documentPane(), e.inspector(),
			}}
		}
		return core.View{TestID: "tool-workspace", Style: fill, Children: []core.Node{content}}
	})
}

func (e *editor) fileIntake(compact bool) core.Node {
	cx := e.cx
	headingLabel, action := message(locales.InputFilesHeading), message(locales.PickPDF)
	var hint message
	if e.isConversion() {
		action = locales.PickDocument
	} else if e.tool == request.MergePDF {
		hint = locales.ChooseFiles
		action = locales.AddPDF
	} else if e.tool == request.SearchPDF {
		hint = locales.SearchLibraryHint
		action = locales.AddPDF
	} else if e.tool == request.InvoiceToExcel {
		hint = locales.InvoiceInputHint
		action = locales.AddPDF
	} else if e.isImageImport() {
		hint, action = locales.ChooseImages, locales.AddImages
	}
	if compact {
		row := ui.FormRow{TitleFunc: func() string { return action(cx) }, Icon: lucide.FilePlus, MinHeight: 56,
			TestID: "pick-pdf", OnPress: e.pick, Disabled: func() bool { return e.active.Get() != idle }}
		if hint != nil {
			row.DetailFunc = func() string { return hint(cx) }
		}
		return core.Scroll{Style: fill, Children: []core.Node{
			core.View{Style: core.Style{Gap: 8, Padding: core.All(16)}, Children: []core.Node{
				ui.FormSection{TitleFunc: func() string { return headingLabel(cx) }, Children: []core.Node{row}},
				statusText(cx, e.fileStatus),
			}},
		}}
	}
	colors := ui.ColorsOf(cx)
	var description core.Node
	if hint != nil {
		description = core.Text{ContentFunc: func() string { return hint(cx) }, StyleFunc: ui.Colored(colors.Muted)}
	}
	return core.View{Style: fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 10, Padding: core.All(16)}),
		Children: []core.Node{ui.Icon(lucide.FolderOpen, 34, colors.Faint), heading(cx, headingLabel, 2), description, e.pickButton(false), statusText(cx, e.fileStatus)}}
}

func (e *editor) documentFile(compact bool) core.Node {
	cx := e.cx
	replace := message(locales.ReplacePDF)
	if e.isConversion() {
		replace = locales.PickDocument
	}
	fileName := func() string {
		files := e.files.Get()
		if e.tool == request.SearchPDF {
			return locales.IndexedPDFCount(cx, len(e.analysis.Get().search))
		}
		if e.tool == request.InvoiceToExcel {
			return locales.InvoiceFileCount(cx, len(files))
		}
		if len(files) == 0 {
			return ""
		}
		return files[0].Name
	}
	if compact {
		return core.View{TestID: "document-file", Style: core.Style{Padding: core.Edges{Left: 12, Right: 12, Top: 8, Bottom: 8}, Gap: 6},
			Children: []core.Node{
				ui.FormSection{Children: []core.Node{ui.FormRow{
					TitleFunc: fileName, TitleMaxLines: 1, DetailFunc: func() string { return replace(cx) },
					LabelFunc: func() string { return replace(cx) }, Icon: lucide.FileText, MinHeight: 52,
					TestID: "pick-pdf", OnPress: e.pick, Disabled: func() bool { return e.active.Get() != idle },
				}}},
				statusText(cx, e.fileStatus),
			}}
	}
	name := core.Text{ContentFunc: fileName, MaxLines: 1,
		Style: core.Style{Width: core.Pct(100), FontWeight: ui.Medium, FontSize: 13, TextOverflow: core.EllipsizeTail}}
	return core.View{TestID: "document-file", Class: surfaceClass + " border-b " + dividerClass,
		Style: core.Style{Gap: 4, Padding: core.Edges{Left: 10, Right: 10, Top: 7, Bottom: 7}},
		Children: []core.Node{
			core.View{Style: core.Style{AlignItems: core.AlignStart, Gap: 6}, Children: []core.Node{name, e.pickButton(false)}},
			statusText(cx, e.fileStatus),
		}}
}

func (e *editor) pagePane() core.Node {
	cx := e.cx
	return core.View{Class: surfaceClass + " border-r " + dividerClass, Style: core.Style{Width: core.Pt(238), FlexShrink: core.NoShrink},
		Children: []core.Node{
			e.documentFile(false),
			core.View{Style: fill.Merge(core.Style{Padding: core.All(8), Gap: 6}), Children: []core.Node{
				heading(cx, locales.PagePaneHeading, 2),
				statusText(cx, e.pageStatus),
				core.Dynamic(func(view *core.Scope) core.Node {
					if p := e.preview.Get(); p != nil && p.ready.Get() {
						return e.pages(view, p, nil)
					}
					return nil
				}),
			}},
		}}
}

func (e *editor) compactDocument(openPreview func()) core.Node {
	return core.View{Style: fill, Children: []core.Node{
		e.documentFile(true),
		core.Dynamic(func(view *core.Scope) core.Node {
			p := e.preview.Get()
			if p == nil {
				return nil
			}
			if !p.ready.Get() {
				return e.previewStatus(p)
			}
			if e.hasToolSettings() {
				controls := e.toolSettings()
				settings := core.Scroll{Style: fill.Merge(core.Style{Padding: core.All(12)}), Children: []core.Node{controls}}
				if !e.supportsPageTargets() && e.tool != request.AnnotatePDF && e.tool != request.RedactPDF {
					return settings
				}
				settings.Style = settings.Style.Merge(core.Style{MaxHeight: core.Pct(55)})
				return core.View{Style: fill, Children: []core.Node{settings, e.pages(view, p, openPreview)}}
			}
			_, controls := e.pageOptions(true)
			return core.View{Class: surfaceClass, Style: fill.Merge(core.Style{Padding: core.Edges{Left: 10, Right: 10, Bottom: 5}, Gap: 5}),
				Children: []core.Node{
					core.View{Style: actionRow.Merge(core.Style{Padding: core.Edges{Top: 6}}), Children: controls},
					statusText(e.cx, e.pageStatus),
					e.pages(view, p, openPreview),
				}}
		}),
		e.resultControls(true),
	}}
}

func (e *editor) fileQueue(compact bool, openPreview func()) core.Node {
	cx := e.cx
	style := fill
	if !compact {
		style = core.Style{Width: core.Pt(240), FlexShrink: core.NoShrink}
	}
	return core.View{Class: surfaceClass + " border-r " + dividerClass, Style: style, Children: []core.Node{
		core.View{TestID: "file-queue-header", Class: "border-b " + dividerClass, Style: core.Style{Gap: 6, AlignItems: core.AlignStart, Padding: core.All(12)},
			Children: []core.Node{
				heading(cx, locales.OrderHeading, 2),
				e.pickButton(compact),
				core.Show{When: func() bool { return e.tool == request.MergePDF && len(e.files.Get()) < limits.MinFiles }, Then: func(_ *core.Scope) core.Node {
					return core.Text{Class: mutedClass, ContentFunc: func() string { return locales.ChooseFiles(cx) }}
				}},
				statusText(cx, e.fileStatus),
			}},
		core.Scroll{Style: fill.Merge(core.Style{Padding: core.Edges{Left: 12, Right: 12, Bottom: 8}}),
			Children: []core.Node{core.Dynamic(func(_ *core.Scope) core.Node {
				return e.mergeFiles(e.files.Get(), openPreview)
			})}},
	}}
}

func (e *editor) inspector() core.Node {
	cx := e.cx
	return core.Scroll{Class: surfaceClass + " border-l " + dividerClass,
		Style: core.Style{Width: core.Pt(240), FlexShrink: core.NoShrink, Padding: core.All(12)},
		Children: []core.Node{core.View{Style: core.Style{Gap: 14}, Children: []core.Node{
			core.Dynamic(func(_ *core.Scope) core.Node {
				if e.hasToolSettings() {
					return e.toolSettings()
				}
				hint, controls := message(locales.OrderFiles), []core.Node(nil)
				if e.tool != request.MergePDF {
					p := e.preview.Get()
					if p == nil || !p.ready.Get() {
						return nil
					}
					hint, controls = e.pageOptions(false)
				}
				return core.View{Class: "border-b " + dividerClass, Style: core.Style{Gap: 8, Padding: core.Edges{Bottom: 12}},
					Children: []core.Node{
						heading(cx, locales.OperationsHeading, 2),
						core.Text{Class: mutedClass, ContentFunc: func() string { return hint(cx) }},
						core.View{Style: actionRow, Children: controls},
					}}
			}),
			core.Show{When: func() bool { return e.tool != request.SearchPDF }, Then: func(*core.Scope) core.Node { return e.resultControls(false) }},
		}}},
	}
}
