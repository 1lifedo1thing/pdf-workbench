package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
	"pdfworkbench/internal/document/request"
)

type output struct {
	originalBytes, outputBytes int64
	originalUsed               bool
	partial                    bool
	warnings                   []request.ConversionWarning
	save                       core.SaveOptions
	cleanup                    func()
}

func (out *output) discard() {
	if out != nil && out.cleanup != nil {
		out.cleanup()
	}
}

type action int

const (
	idle action = iota
	picking
	generating
	saving
)

type editor struct {
	cx       *core.Scope
	lifetime context.Context
	cache    string
	tool     request.Tool

	files          *core.Signal[[]core.File]
	active         *core.Signal[action]
	status         *core.Signal[message]
	fileStatus     *core.Signal[message]
	pageStatus     *core.Signal[message]
	result         *core.Signal[*output]
	preview        *core.Signal[*previewSession]
	resultPreview  *core.Signal[*previewSession]
	showResult     *core.Signal[bool]
	mergeIndex     *core.Signal[int]
	current        *core.Signal[int]
	order          *core.Signal[[]int]
	selected       *core.Signal[map[int]bool]
	rotation       *core.Signal[int]
	pageRotations  *core.Signal[map[int]int]
	pageHistory    *core.Signal[[]pageEdit]
	cancelJob      context.CancelFunc
	options        *core.Signal[toolOptions]
	watermarkFile  *core.Signal[core.File]
	analysis       *core.Signal[analysisData]
	analysisCancel context.CancelFunc
	fields         *core.Signal[map[string]string]
	regions        *core.Signal[[]request.Region]
	tables         *core.Signal[*tableReview]
}

func newEditor(cx *core.Scope, tool request.Tool) *editor {
	e := &editor{
		cx: cx, lifetime: cx.Context(), cache: cx.CacheDir(), tool: tool,
		files:         core.NewSignalFunc[[]core.File](cx, nil, nil),
		active:        core.NewSignal(cx, idle),
		status:        core.NewSignalFunc[message](cx, nil, nil),
		fileStatus:    core.NewSignalFunc[message](cx, nil, nil),
		pageStatus:    core.NewSignalFunc[message](cx, nil, nil),
		result:        core.NewSignal[*output](cx, nil),
		preview:       core.NewSignal[*previewSession](cx, nil),
		resultPreview: core.NewSignal[*previewSession](cx, nil),
		showResult:    core.NewSignal(cx, false),
		mergeIndex:    core.NewSignal(cx, -1),
		current:       core.NewSignal(cx, 0),
		order:         core.NewSignalFunc[[]int](cx, nil, nil),
		selected:      core.NewSignalFunc(cx, map[int]bool{}, nil),
		rotation:      core.NewSignal(cx, 90),
		options:       core.NewSignal(cx, defaultToolOptions()),
		watermarkFile: core.NewSignalFunc[core.File](cx, core.File{}, nil),
		analysis:      core.NewSignalFunc[analysisData](cx, analysisData{}, nil),
		fields:        core.NewSignalFunc[map[string]string](cx, nil, nil),
		regions:       core.NewSignalFunc[[]request.Region](cx, nil, nil),
		tables:        core.NewSignal[*tableReview](cx, nil),
	}
	if tool == request.OrganizePDF {
		e.pageRotations = core.NewSignalFunc[map[int]int](cx, nil, nil)
		e.pageHistory = core.NewSignalFunc[[]pageEdit](cx, nil, nil)
	}
	if tool == request.SearchPDF {
		e.loadSearchLibrary(nil)
	}
	cx.Cleanup(func() {
		if e.analysisCancel != nil {
			e.analysisCancel()
		}
		if e.cancelJob != nil {
			e.cancelJob()
		}
		if p := e.preview.GetUntracked(); p != nil {
			p.stop()
		}
		e.discardResult()
		release(e.files.GetUntracked())
		release([]core.File{e.watermarkFile.GetUntracked()})
	})
	return e
}

type analysisData struct {
	loading bool
	err     message
	notice  message
	info    *request.PDFInfo
	search  []indexedSearchPDF
	fields  []request.FormField
}

func (e *editor) loadAnalysis(files []core.File) {
	if e.tool == request.SearchPDF {
		e.loadSearchLibrary(files)
		return
	}
	var tool request.Tool
	switch e.tool {
	case request.InfoPDF, request.MetadataPDF:
		tool = request.InfoPDF
	case request.FillPDF:
		tool = request.FormFields
	default:
		return
	}
	if e.analysisCancel != nil {
		e.analysisCancel()
	}
	ctx, cancel := context.WithCancel(e.lifetime)
	e.analysisCancel = cancel
	e.analysis.Set(analysisData{loading: true})
	go func() {
		out, err := generate(ctx, ctx, e.cache, files, request.Task{Tool: tool})
		var result analysisData
		if err == nil && out != nil {
			switch tool {
			case request.InfoPDF:
				err = json.Unmarshal(out.save.Data, &result.info)
			case request.FormFields:
				err = json.Unmarshal(out.save.Data, &result.fields)
			}
		}
		if err == nil && out == nil {
			err = failure.Processing
		}
		if err != nil {
			result.err = failureMessage(err)
		}
		out.discard()
		if ctx.Err() == nil {
			e.cx.Post(func() {
				if ctx.Err() == nil {
					e.analysis.Set(result)
				}
				cancel()
			})
		} else {
			cancel()
		}
	}()
}

func (e *editor) clearResult() {
	e.tables.Set(nil)
	e.discardResult()
	e.resultPreview.Set(nil)
	e.showResult.Set(false)
	e.result.Set(nil)
	e.status.Set(nil)
}

func (e *editor) discardResult() {
	p := e.resultPreview.GetUntracked()
	if p != nil {
		p.stop()
	}
	out := e.result.GetUntracked()
	if out == nil {
		return
	}
	if p == nil || out.save.Path == "" {
		out.discard()
		return
	}
	// Windows can keep the output path busy until the preview closes it.
	go func() {
		<-p.closed
		out.discard()
	}()
}

func (e *editor) pick() {
	if e.active.GetUntracked() != idle {
		return
	}
	kind, imageImport := e.tool.ImageImportKind()
	multiple := e.tool == request.MergePDF || e.tool == request.SearchPDF || e.tool == request.InvoiceToExcel || imageImport
	e.fileStatus.Set(nil)
	e.active.Set(picking)
	types := []string{"application/pdf", ".pdf"}
	if imageImport {
		types = importImageTypes(kind)
	}
	if _, conversion := e.tool.Conversion(); conversion {
		types = nil // Identify by content, including files with missing extensions.
	}
	e.cx.PickFiles(core.PickFilesOptions{Multiple: multiple, Types: types}, func(picked []core.File, err error) {
		if e.lifetime.Err() != nil {
			release(picked)
			return
		}
		e.active.Set(idle)
		if err != nil {
			release(picked)
			e.fileStatus.Set(locales.PickFailed)
			return
		}
		if len(picked) == 0 {
			return
		}
		previous := e.files.GetUntracked()
		if e.tool == request.InvoiceToExcel && len(previous)+len(picked) > request.MaxInvoiceFiles {
			release(picked)
			e.fileStatus.Set(locales.InvoiceFileLimit)
			return
		}
		next := picked
		if multiple {
			next = append(slices.Clone(previous), picked...)
		}
		e.clearResult()
		e.files.Set(next)
		if e.tool == request.InvoiceToExcel && len(next) >= request.MaxInvoiceFiles {
			e.fileStatus.Set(locales.InvoiceBatchFull)
		} else if len(picked) == core.MaxPicked {
			switch {
			case imageImport:
				e.fileStatus.Set(locales.ImagePickerBatch)
			case e.tool == request.MergePDF || e.tool == request.SearchPDF:
				e.fileStatus.Set(locales.PdfPickerBatch)
			}
		}
		if !multiple {
			e.current.Set(1)
			e.order.Set(nil)
			e.pageStatus.Set(nil)
			e.selected.Set(map[int]bool{})
			e.rotation.Set(90)
			if e.tool == request.OrganizePDF {
				e.pageRotations.Set(nil)
				e.pageHistory.Set(nil)
			}
			e.regions.Set(nil)
			e.fields.Set(nil)
			if e.tool == request.ProtectPDF || e.tool == request.UnlockPDF {
				e.updateOptions(func(o *toolOptions) { o.password, o.confirmPassword = "", "" })
			}
			if _, conversion := e.tool.Conversion(); conversion {
				e.updateOptions(func(o *toolOptions) { o.sheet = "" })
			}
			if !e.standaloneUtility() {
				e.loadPreview(next[0], 1)
			}
			e.loadAnalysis(next)
			release(previous)
		} else if e.tool == request.SearchPDF {
			e.loadAnalysis(next)
		}
	})
}

func (e *editor) changeFiles(next []core.File) {
	e.clearResult()
	e.files.Set(next)
}

func (e *editor) loadPreview(file core.File, page int) {
	old := e.preview.GetUntracked()
	if old != nil {
		old.stop()
	}
	e.preview.Set(newPreviewSession(e, file, nil, page))
}

func (e *editor) setSelected(next map[int]bool) {
	if e.tool != request.OrganizePDF {
		e.clearResult()
	}
	e.pageStatus.Set(nil)
	e.selected.Set(next)
}

func (e *editor) toggle(page int) {
	selection := maps.Clone(e.selected.GetUntracked())
	if selection[page] {
		delete(selection, page)
	} else {
		if e.tool == request.DeletePDF && len(selection)+1 >= len(e.order.GetUntracked()) {
			e.pageStatus.Set(locales.KeepOnePage)
			return
		}
		selection[page] = true
	}
	e.setSelected(selection)
}

func (e *editor) canGenerate() bool {
	if e.active.Get() != idle {
		return false
	}
	if e.tool == request.MergePDF {
		return len(e.files.Get()) >= limits.MinFiles
	}
	if e.isImageImport() {
		return len(e.files.Get()) > 0
	}
	if e.standaloneUtility() {
		if e.tool == request.InvoiceToExcel {
			return len(e.files.Get()) > 0 && e.toolOptionsReady()
		}
		return e.tool != request.InfoPDF && len(e.files.Get()) == 1 && e.toolOptionsReady()
	}
	if e.tool == request.SearchPDF {
		return false
	}
	if len(e.order.Get()) == 0 {
		return false
	}
	if e.hasToolSettings() {
		return e.toolOptionsReady()
	}
	switch e.tool {
	case request.SplitPDF, request.OrganizePDF:
		return true
	default:
		return len(e.selected.Get()) > 0
	}
}

func (e *editor) startJob() {
	if !e.canGenerate() {
		return
	}
	e.clearResult()
	task := request.Task{Tool: e.tool}
	switch e.tool {
	case request.SplitPDF:
		task.SplitPoints = slices.Sorted(maps.Keys(e.selected.GetUntracked()))
	case request.OrganizePDF:
		task.Order = e.order.GetUntracked()
		task.PageRotations = e.pageRotations.GetUntracked()
	default:
		task.Pages = slices.Sorted(maps.Keys(e.selected.GetUntracked()))
		task.Rotation = e.rotation.GetUntracked()
	}
	files := e.files.GetUntracked()
	if e.tool == request.InvoiceToExcel {
		task.FileNames = make([]string, len(files))
		task.Language = i18n.Language(e.cx)
		for i, file := range files {
			task.FileNames[i] = file.Name
		}
	}
	e.applyToolOptions(&task)
	if e.tool == request.PDFToExcel {
		task.Tool = request.DetectTables
	}
	_, conversion := e.tool.Conversion()
	if conversion {
		task.Conversion = &request.Conversion{Name: files[0].Name, Sheet: e.options.GetUntracked().sheet}
	}
	if task.Password != "" {
		e.updateOptions(func(o *toolOptions) { o.password, o.confirmPassword = "", "" })
	}
	if task.Watermark != nil && task.Watermark.Image {
		files = append(slices.Clone(files), e.watermarkFile.GetUntracked())
	}
	job, cancel := context.WithCancel(e.lifetime)
	e.cancelJob = cancel
	e.active.Set(generating)
	busy, cancelled, complete := message(locales.Generating), message(locales.TaskCancelled), message(locales.TaskComplete)
	if e.tool == request.PDFToExcel {
		busy = locales.DetectingTables
	} else if e.tool == request.InvoiceToExcel {
		busy = locales.ExtractingInvoices
	}
	if e.tool == request.MergePDF {
		busy, cancelled, complete = locales.Merging, locales.MergeCancelled, locales.MergeComplete
	}
	e.status.Set(busy)
	task.Progress = func(done, total int) {
		e.cx.Post(func() {
			if job.Err() == nil && e.active.GetUntracked() == generating {
				text := locales.ProcessedPages
				if conversion {
					text = locales.ConversionProgress
				}
				e.status.Set(func(cx *core.Scope) string { return text(cx, fmt.Sprint(done), fmt.Sprint(total)) })
			}
		})
	}
	go func() {
		next, err := generate(job, e.lifetime, e.cache, files, task)
		var tables request.TableDetection
		if task.Tool == request.DetectTables && err == nil {
			err = json.Unmarshal(next.save.Data, &tables)
			next.discard()
			next = nil
		}
		task.Password = ""
		e.cx.Post(func() {
			if job.Err() != nil {
				err = job.Err()
			}
			cancel()
			e.cancelJob = nil
			e.active.Set(idle)
			switch {
			case errors.Is(err, context.Canceled):
				next.discard()
				e.status.Set(cancelled)
			case err != nil:
				next.discard()
				e.status.Set(failureMessage(err))
			case task.Tool == request.DetectTables:
				if len(tables.Tables) > 0 {
					e.current.Set(tables.Tables[0].Region.Page)
				}
				e.tables.Set(newTableReview(e.cx, tables))
				e.showResult.Set(true)
				e.status.Set(nil)
			default:
				e.result.Set(next)
				if e.previewsOutput() {
					e.loadResultPreview(next)
				}
				if e.tool == request.CompressPDF {
					complete = next.compressionStatus()
				} else if next.partial {
					complete = locales.PartialImages
				}
				e.status.Set(complete)
			}
		})
	}()
}

func (e *editor) save() {
	result := e.result.GetUntracked()
	if result == nil || e.active.GetUntracked() != idle {
		return
	}
	e.active.Set(saving)
	e.cx.SaveFile(result.save, func(saved bool, _ string, err error) {
		if e.lifetime.Err() != nil {
			return
		}
		e.active.Set(idle)
		switch {
		case err != nil:
			e.status.Set(locales.SaveFailed)
		case saved:
			e.status.Set(locales.ExportComplete)
		}
	})
}

func (e *editor) toolTitle() message { return toolCopyByID[e.tool].title }

func (e *editor) pickButton(compact bool) ui.Button {
	pick := button(e.cx, func(cx *core.Scope) string {
		switch {
		case e.isConversion():
			return locales.PickDocument(cx)
		case e.tool == request.MergePDF:
			return locales.AddPDF(cx)
		case e.tool == request.SearchPDF || e.tool == request.InvoiceToExcel:
			return locales.AddPDF(cx)
		case e.isImageImport():
			return locales.AddImages(cx)
		case len(e.files.Get()) == 0:
			return locales.PickPDF(cx)
		default:
			return locales.ReplacePDF(cx)
		}
	}, false, e.pick)
	pick.Disabled = func() bool { return e.active.Get() != idle }
	pick.TestID = "pick-pdf"
	pick.Icon = lucide.FilePlus
	if compact {
		pick.Style.MinHeight = core.Pt(44)
	}
	return pick
}

func (e *editor) selectMergeFile(index int) {
	files := e.files.GetUntracked()
	if index < 0 || index >= len(files) || e.mergeIndex.GetUntracked() == index {
		return
	}
	e.mergeIndex.Set(index)
	e.order.Set(nil)
	e.current.Set(1)
	e.loadPreview(files[index], 1)
}

func (e *editor) mergeFiles(files []core.File, openPreview func()) core.Node {
	var rows []core.Node
	for index, file := range files {
		move := func(offset int) {
			next := slices.Clone(files)
			target := index + offset
			next[index], next[target] = next[target], next[index]
			switch e.mergeIndex.GetUntracked() {
			case index:
				e.mergeIndex.Set(target)
			case target:
				e.mergeIndex.Set(index)
			}
			e.changeFiles(next)
		}
		preview := e.editButton(locales.PreviewHeading, func() {
			e.selectMergeFile(index)
			if openPreview != nil {
				openPreview()
			}
		})
		preview.LabelFunc = func() string { return locales.PreviewMergeFile(e.cx, file.Name) }
		preview.TestID = "preview-merge-file"
		var actions []core.Node
		if e.tool == request.MergePDF {
			actions = append(actions, preview)
		}
		if index > 0 {
			actions = append(actions, e.editButton(locales.MoveUp, func() { move(-1) }))
		}
		if index+1 < len(files) {
			actions = append(actions, e.editButton(locales.MoveDown, func() { move(1) }))
		}
		actions = append(actions, e.editButton(locales.Remove, func() {
			switch selected := e.mergeIndex.GetUntracked(); {
			case selected == index:
				if p := e.preview.GetUntracked(); p != nil {
					p.stop()
				}
				e.preview.Set(nil)
				e.mergeIndex.Set(-1)
			case selected > index:
				e.mergeIndex.Set(selected - 1)
			}
			release(files[index : index+1])
			e.changeFiles(slices.Delete(slices.Clone(files), index, index+1))
		}))
		rows = append(rows, core.View{Class: "border-b " + dividerClass, ClassFunc: func() string {
			if e.mergeIndex.Get() == index {
				return "bg-blue-50 dark:bg-blue-950"
			}
			return ""
		}, Style: core.Style{Gap: 6, Padding: core.All(8)}, Children: []core.Node{
			filename(fmt.Sprintf("%d. %s", index+1, file.Name)),
			core.View{Style: actionRow, Children: actions},
		}})
	}
	return core.View{Style: core.Style{Gap: 8}, Children: rows}
}

var actionRow = core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Wrap: core.Wrap, Gap: 6}

func (e *editor) editButton(label message, press func()) ui.Button {
	control := button(e.cx, label, true, press)
	control.Disabled = func() bool { return e.active.Get() != idle }
	return control
}

func filename(name string) core.Text {
	// Give unbroken filenames wrap opportunities while preserving the real name.
	var text strings.Builder
	remaining := 18
	for _, r := range name {
		if remaining == 0 {
			text.WriteRune('\u200b')
			remaining = 18
		}
		text.WriteRune(r)
		remaining--
		if r == ' ' || r == '/' || r == '-' || r == '_' || r == '.' {
			remaining = 18
		}
	}
	return core.Text{Content: text.String(), Label: name,
		Style: core.Style{Width: core.Pct(100), FlexShrink: core.Shrink(1), FontWeight: core.FontWeightMedium}}
}

func (e *editor) resultControls(compact bool) core.Node {
	cx := e.cx
	generateText, saveText, cancelText := message(locales.GeneratePDF), message(locales.SavePDF), message(locales.CancelTask)
	switch e.tool {
	case request.MergePDF:
		generateText, cancelText = locales.MergePDF, locales.CancelMerge
	case request.SplitPDF:
		generateText, saveText = locales.GenerateZIP, locales.SaveZIP
	case request.EmbeddedImages:
		generateText, saveText = locales.GenerateZIP, locales.SaveZIP
	case request.PDFToExcel:
		generateText, saveText = locales.DetectTables, locales.SaveExcel
	case request.InvoiceToExcel:
		generateText, saveText = locales.ExtractInvoices, locales.SaveExcel
	case request.PDFToText:
		generateText, saveText = locales.ExtractText, locales.SaveText
	}
	if _, imageExport := e.tool.ImageExportKind(); imageExport {
		generateText = locales.GenerateImages
	}
	if _, textExport := e.tool.TextExportKind(); textExport {
		generateText, saveText = locales.GenerateDocument, locales.SaveDocument
	}
	defaultSave := saveText
	saveText = func(cx *core.Scope) string {
		if out := e.result.Get(); out != nil {
			switch {
			case out.originalUsed:
				return locales.SaveOriginal(cx)
			case out.save.MIME == "application/zip":
				return locales.SaveZIP(cx)
			case strings.HasPrefix(out.save.MIME, "image/"):
				return locales.SaveImage(cx)
			}
		}
		return defaultSave(cx)
	}
	run := button(cx, generateText, false, e.startJob)
	run.Disabled = func() bool { return !e.canGenerate() }
	run.TestID = "generate-result"
	save := button(cx, saveText, true, e.save)
	save.Disabled = func() bool { return e.active.Get() != idle }
	save.TestID = "save-result"
	preview := core.Show{
		When: func() bool { return (e.resultPreview.Get() != nil || e.tables.Get() != nil) && !e.showResult.Get() },
		Then: func(*core.Scope) core.Node {
			control := button(cx, locales.ResultPreview, true, func() { e.showResult.Set(true) })
			control.TestID = "show-result-preview"
			return control
		},
	}
	cancel := button(cx, cancelText, true, func() {
		if e.cancelJob != nil {
			e.cancelJob()
			e.status.Set(locales.Cancelling)
		}
	})
	if compact {
		touchSize := core.Style{MinHeight: core.Pt(44)}
		run.Style = run.Style.Merge(touchSize)
		cancel.Style = cancel.Style.Merge(touchSize)
		save.Style = save.Style.Merge(touchSize)
		save.Variant = ui.ButtonPrimary
		save.Icon = lucide.Download
		return core.View{TestID: "export-bar", Class: surfaceClass + " border-t " + dividerClass,
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, Padding: core.Symmetric(7, 12)},
			Children: []core.Node{
				core.View{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), FlexBasis: core.Pt(0), MinWidth: core.Pt(0)},
					Children: []core.Node{statusText(cx, e.status)}},
				preview,
				core.Dynamic(func(_ *core.Scope) core.Node {
					switch {
					case e.active.Get() == generating:
						return cancel
					case e.result.Get() != nil && e.tool != request.PDFToExcel:
						return save
					default:
						return run
					}
				}),
			}}
	}
	return core.View{Style: core.Style{Gap: 10, AlignItems: core.AlignStart},
		Children: []core.Node{
			heading(cx, locales.ResultHeading, 2),
			core.Dynamic(func(_ *core.Scope) core.Node {
				if e.active.Get() == generating {
					return cancel
				}
				if !e.showResult.Get() {
					return run
				}
				return nil
			}),
			core.Show{When: func() bool { return e.result.Get() != nil && e.tool != request.PDFToExcel }, Then: func(_ *core.Scope) core.Node { return save }},
			preview,
			statusText(cx, e.status),
		}}
}
