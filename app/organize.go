package main

import (
	"maps"
	"slices"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/request"
)

type pageEdit struct {
	order     []int
	rotations map[int]int
	selected  map[int]bool
	current   int
}

func (e *editor) pageEdit() pageEdit {
	return pageEdit{
		order: e.order.GetUntracked(), rotations: e.pageRotations.GetUntracked(),
		selected: e.selected.GetUntracked(), current: e.current.GetUntracked(),
	}
}

func (e *editor) restorePageEdit(edit pageEdit) {
	e.clearResult()
	e.pageStatus.Set(nil)
	e.order.Set(edit.order)
	e.pageRotations.Set(edit.rotations)
	e.selected.Set(edit.selected)
	e.current.Set(edit.current)
}

func (e *editor) applyPageEdit(edit pageEdit) {
	e.pageHistory.Set(append(e.pageHistory.GetUntracked(), e.pageEdit()))
	e.restorePageEdit(edit)
}

func (e *editor) undoPageEdit() {
	history := e.pageHistory.GetUntracked()
	if e.active.GetUntracked() != idle || len(history) == 0 {
		return
	}
	last := history[len(history)-1]
	e.pageHistory.Set(slices.Delete(history, len(history)-1, len(history)))
	e.restorePageEdit(last)
}

func (e *editor) movePage(page, target int) {
	if e.active.GetUntracked() != idle {
		return
	}
	edit := e.pageEdit()
	order := edit.order
	from := slices.Index(order, page)
	if from < 0 || target < 0 || target >= len(order) || target == from {
		return
	}
	edit.order = slices.Clone(order)
	if from < target {
		copy(edit.order[from:target], order[from+1:target+1])
	} else {
		copy(edit.order[target+1:from+1], order[target:from])
	}
	edit.order[target] = page
	e.applyPageEdit(edit)
}

func (e *editor) rotateSelectedPages(angle int) {
	edit := e.pageEdit()
	if e.active.GetUntracked() != idle || len(edit.selected) == 0 {
		return
	}
	rotations := make(map[int]int, len(edit.rotations))
	maps.Copy(rotations, edit.rotations)
	for page := range edit.selected {
		rotation := (rotations[page] + angle) % 360
		if rotation == 0 {
			delete(rotations, page)
		} else {
			rotations[page] = rotation
		}
	}
	edit.rotations = rotations
	e.applyPageEdit(edit)
}

func (e *editor) deleteSelectedPages() {
	edit := e.pageEdit()
	if e.active.GetUntracked() != idle || len(edit.selected) == 0 {
		return
	}
	if len(edit.selected) == len(edit.order) {
		e.pageStatus.Set(locales.KeepOnePage)
		return
	}
	oldPosition := slices.Index(edit.order, edit.current)
	edit.order = slices.DeleteFunc(slices.Clone(edit.order), func(page int) bool { return edit.selected[page] })
	edit.rotations = maps.Clone(edit.rotations)
	for page := range edit.selected {
		delete(edit.rotations, page)
	}
	if edit.selected[edit.current] {
		edit.current = edit.order[min(max(0, oldPosition), len(edit.order)-1)]
	}
	edit.selected = nil
	e.applyPageEdit(edit)
}

func (e *editor) pageRotation(page int) int {
	switch e.tool {
	case request.RotatePDF:
		if e.selected.Get()[page] {
			return e.rotation.Get()
		}
	case request.OrganizePDF:
		return e.pageRotations.Get()[page]
	}
	return 0
}

func (e *editor) organizeControls() []core.Node {
	left := e.editButton(locales.OrganizeRotateLeft, func() { e.rotateSelectedPages(270) })
	left.TestID = "organize-rotate-left"
	right := e.editButton(locales.OrganizeRotateRight, func() { e.rotateSelectedPages(90) })
	right.TestID = "organize-rotate-right"
	remove := e.editButton(locales.OrganizeDelete, e.deleteSelectedPages)
	remove.TestID = "organize-delete"
	undo := e.editButton(locales.OrganizeUndo, e.undoPageEdit)
	undo.TestID = "organize-undo"
	selectionDisabled := func() bool { return e.active.Get() != idle || len(e.selected.Get()) == 0 }
	left.Disabled, right.Disabled, remove.Disabled = selectionDisabled, selectionDisabled, selectionDisabled
	undo.Disabled = func() bool { return e.active.Get() != idle || len(e.pageHistory.Get()) == 0 }
	return []core.Node{left, right, remove, undo}
}
