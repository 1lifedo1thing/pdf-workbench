package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/limits"
	"pdfworkbench/internal/document/request"
)

type output struct {
	save    core.SaveOptions
	cleanup func()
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

	files      *core.Signal[[]core.File]
	active     *core.Signal[action]
	status     *core.Signal[message]
	fileStatus *core.Signal[message]
	pageStatus *core.Signal[message]
	result     *core.Signal[*output]
	preview    *core.Signal[*previewSession]
	order      *core.Signal[[]int]
	selected   *core.Signal[map[int]bool]
	rotation   *core.Signal[int]
	cancelJob  context.CancelFunc
}

func newEditor(cx *core.Scope, tool request.Tool) *editor {
	e := &editor{
		cx: cx, lifetime: cx.Context(), cache: cx.CacheDir(), tool: tool,
		files:      core.NewSignalFunc[[]core.File](cx, nil, nil),
		active:     core.NewSignal(cx, idle),
		status:     core.NewSignalFunc[message](cx, nil, nil),
		fileStatus: core.NewSignalFunc[message](cx, nil, nil),
		pageStatus: core.NewSignalFunc[message](cx, nil, nil),
		result:     core.NewSignal[*output](cx, nil),
		preview:    core.NewSignal[*previewSession](cx, nil),
		order:      core.NewSignalFunc[[]int](cx, nil, nil),
		selected:   core.NewSignalFunc(cx, map[int]bool{}, nil),
		rotation:   core.NewSignal(cx, 90),
	}
	cx.Cleanup(func() {
		if e.cancelJob != nil {
			e.cancelJob()
		}
		e.result.GetUntracked().discard()
		if p := e.preview.GetUntracked(); p != nil {
			p.stop()
		}
		release(e.files.GetUntracked())
	})
	return e
}

func (e *editor) clearResult() {
	e.result.GetUntracked().discard()
	e.result.Set(nil)
	e.status.Set(nil)
}

func (e *editor) pick() {
	if e.active.GetUntracked() != idle {
		return
	}
	multiple := e.tool == request.MergePDF
	limit := 1
	if multiple {
		limit = limits.MaxFiles + 1
	}
	e.fileStatus.Set(nil)
	e.active.Set(picking)
	e.cx.PickFiles(core.PickFilesOptions{Multiple: multiple, Limit: limit, Types: []string{"application/pdf", ".pdf"}}, func(picked []core.File, err error) {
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
		next := picked
		if multiple {
			next = append(slices.Clone(previous), picked...)
		}
		if err := checkSelection(next); err != nil {
			release(picked)
			e.fileStatus.Set(failureMessage(err))
			return
		}
		e.clearResult()
		e.files.Set(next)
		if !multiple {
			e.order.Set(nil)
			e.pageStatus.Set(nil)
			e.selected.Set(map[int]bool{})
			e.rotation.Set(90)
			e.loadPreview(next[0])
			release(previous)
		}
	})
}

func (e *editor) changeFiles(next []core.File) {
	e.clearResult()
	e.files.Set(next)
}

func (e *editor) loadPreview(file core.File) {
	old := e.preview.GetUntracked()
	if old != nil {
		old.stop()
	}
	e.status.Set(nil)
	e.preview.Set(newPreviewSession(e, file))
}

func (e *editor) setSelected(next map[int]bool) {
	e.clearResult()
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

func (e *editor) movePage(page, target int) {
	order := e.order.GetUntracked()
	from := slices.Index(order, page)
	if from < 0 || target < 0 || target >= len(order) || target == from {
		return
	}
	next := slices.Clone(order)
	if from < target {
		copy(next[from:target], order[from+1:target+1])
	} else {
		copy(next[target+1:from+1], order[target:from])
	}
	next[target] = page
	e.clearResult()
	e.order.Set(next)
}

func (e *editor) canGenerate() bool {
	if e.active.Get() != idle {
		return false
	}
	if e.tool == request.MergePDF {
		return len(e.files.Get()) >= limits.MinFiles
	}
	if len(e.order.Get()) == 0 {
		return false
	}
	switch e.tool {
	case request.SplitPDF, request.ReorderPDF:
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
	case request.ReorderPDF:
		task.Order = e.order.GetUntracked()
	default:
		task.Pages = slices.Sorted(maps.Keys(e.selected.GetUntracked()))
		task.Rotation = e.rotation.GetUntracked()
	}
	files := e.files.GetUntracked()
	job, cancel := context.WithCancel(e.lifetime)
	e.cancelJob = cancel
	e.active.Set(generating)
	busy, cancelled, complete := message(locales.Generating), message(locales.TaskCancelled), message(locales.TaskComplete)
	if e.tool == request.MergePDF {
		busy, cancelled, complete = locales.Merging, locales.MergeCancelled, locales.MergeComplete
	}
	e.status.Set(busy)
	go func() {
		next, err := generate(job, e.lifetime, e.cache, files, task)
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
			default:
				e.result.Set(next)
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

func (e *editor) view(back func()) core.Node {
	cx := e.cx
	labels := toolCopyByID[e.tool]
	backButton := button(cx, locales.AllTools, true, back)
	backButton.Disabled = func() bool { return e.active.Get() != idle }
	return core.View{Style: core.Style{Gap: 16}, Children: []core.Node{
		core.View{Style: core.Style{AlignItems: core.AlignStart, Gap: 6}, Children: []core.Node{
			backButton,
			heading(cx, labels.title, 1),
			core.Text{Class: mutedClass, ContentFunc: func() string { return labels.description(cx) }},
		}},
		core.View{TestID: "tool-workspace", StyleFunc: func() core.Style {
			if cx.Env().Window().Width >= wideWidth {
				return core.Style{Display: core.DisplayGrid, GridTemplateColumns: "minmax(0, 2fr) minmax(0, 1fr)", AlignItems: core.AlignStart, Gap: 16}
			}
			return core.Style{Gap: 16}
		}, Children: []core.Node{
			core.View{Class: panelClass, Style: core.Style{Padding: core.All(16), Gap: 16}, Children: []core.Node{
				e.fileControls(),
				e.pageControls(),
			}},
			e.resultControls(),
		}},
	}}
}

func (e *editor) fileControls() core.Node {
	cx := e.cx
	pick := button(cx, func(cx *core.Scope) string {
		switch {
		case e.tool == request.MergePDF:
			return locales.AddPDF(cx)
		case len(e.files.Get()) == 0:
			return locales.PickPDF(cx)
		default:
			return locales.ReplacePDF(cx)
		}
	}, true, e.pick)
	pick.Disabled = func() bool { return e.active.Get() != idle }
	return core.View{Style: core.Style{Gap: 8, AlignItems: core.AlignStart}, Children: []core.Node{
		heading(cx, locales.FilesHeading, 2),
		core.Text{Class: mutedClass, ContentFunc: func() string {
			if e.tool == request.MergePDF {
				return locales.ChooseFiles(cx)
			}
			return locales.OneFile(cx)
		}},
		pick,
		statusText(cx, e.fileStatus),
		core.Dynamic(func(_ *core.Scope) core.Node {
			files := e.files.Get()
			if e.tool != request.MergePDF && len(files) != 0 {
				return filename(files[0].Name)
			}
			return nil
		}),
	}}
}

func (e *editor) pageControls() core.Node {
	if e.tool == request.MergePDF {
		return core.Dynamic(func(_ *core.Scope) core.Node {
			if files := e.files.Get(); len(files) > 0 {
				return e.mergeFiles(files)
			}
			return nil
		})
	}
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if p := e.preview.Get(); p != nil {
			return e.previewPanel(cx, p)
		}
		return nil
	})
}

func (e *editor) mergeFiles(files []core.File) core.Node {
	cx := e.cx
	rows := []core.Node{
		heading(cx, locales.OrderHeading, 2),
		core.Text{Class: mutedClass, ContentFunc: func() string { return locales.OrderFiles(cx) }},
	}
	for index, file := range files {
		move := func(offset int) {
			next := slices.Clone(files)
			next[index], next[index+offset] = next[index+offset], next[index]
			e.changeFiles(next)
		}
		var actions []core.Node
		if index > 0 {
			actions = append(actions, e.editButton(locales.MoveUp, func() { move(-1) }))
		}
		if index+1 < len(files) {
			actions = append(actions, e.editButton(locales.MoveDown, func() { move(1) }))
		}
		actions = append(actions, e.editButton(locales.Remove, func() {
			release(files[index : index+1])
			e.changeFiles(slices.Delete(slices.Clone(files), index, index+1))
		}))
		rows = append(rows, core.View{Class: "rounded-xl bg-slate-100 dark:bg-slate-800", Style: core.Style{Gap: 6, Padding: core.All(10)}, Children: []core.Node{
			filename(fmt.Sprintf("%d. %s", index+1, file.Name)),
			core.View{Style: actionRow, Children: actions},
		}})
	}
	return core.View{Style: core.Style{Gap: 8}, Children: rows}
}

var actionRow = core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Wrap: core.Wrap, Gap: 6}

func (e *editor) editButton(label message, press func()) core.Node {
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
		Style: core.Style{Width: core.Pct(100), FlexShrink: 1, FontWeight: core.FontWeightMedium}}
}

func (e *editor) resultControls() core.Node {
	cx := e.cx
	generateText, saveText, cancelText := message(locales.GeneratePDF), message(locales.SavePDF), message(locales.CancelTask)
	switch e.tool {
	case request.MergePDF:
		generateText, cancelText = locales.MergePDF, locales.CancelMerge
	case request.SplitPDF:
		generateText, saveText = locales.GenerateZIP, locales.SaveZIP
	}
	run := button(cx, generateText, false, e.startJob)
	run.Disabled = func() bool { return !e.canGenerate() }
	save := button(cx, saveText, true, e.save)
	save.Disabled = func() bool { return e.active.Get() != idle }
	cancel := button(cx, cancelText, true, func() {
		if e.cancelJob != nil {
			e.cancelJob()
			e.status.Set(locales.Cancelling)
		}
	})
	return core.View{Class: panelClass, Style: core.Style{Padding: core.All(16), Gap: 10, AlignItems: core.AlignStart},
		Children: []core.Node{
			heading(cx, locales.ResultHeading, 2),
			core.Show{When: func() bool { return e.active.Get() == generating }, Then: func(_ *core.Scope) core.Node { return cancel }, Else: func(_ *core.Scope) core.Node { return run }},
			core.Show{When: func() bool { return e.result.Get() != nil }, Then: func(_ *core.Scope) core.Node { return save }},
			statusText(cx, e.status),
		}}
}

func checkSelection(files []core.File) error {
	if len(files) > limits.MaxFiles {
		return limits.ErrTooMany
	}
	var remaining int64 = limits.MaxBytes
	for _, file := range files {
		if file.Size > remaining {
			return limits.ErrSize
		}
		remaining -= max(file.Size, 0)
	}
	return nil
}
