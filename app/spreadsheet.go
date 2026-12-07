package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/request"
)

type tableReview struct {
	detection request.TableDetection
	included  *core.Signal[[]bool]
	table     *core.Signal[int]
	row       *core.Signal[int]
	column    *core.Signal[int]
	layout    *core.Signal[int]
	values    *core.Signal[int]
}

const reviewConfidenceThreshold = 80

func needsOCRReview(cell request.TableCell) bool {
	return cell.Confidence != nil && *cell.Confidence < reviewConfidenceThreshold
}

type tableCellPosition struct{ table, row, column int }

func (r *tableReview) nextOCRCell() tableCellPosition {
	r.layout.Get()
	r.values.Get()
	current := tableCellPosition{r.table.Get(), r.row.Get(), r.column.Get()}
	included := r.included.Get()
	first := tableCellPosition{table: -1}
	for i, table := range r.detection.Tables {
		if !included[i] {
			continue
		}
		for row, cells := range table.Cells {
			for col, cell := range cells {
				if !needsOCRReview(cell) {
					continue
				}
				at := tableCellPosition{i, row, col}
				if i > current.table || (i == current.table &&
					(row > current.row || (row == current.row && col > current.column))) {
					return at
				}
				if first.table < 0 {
					first = at
				}
			}
		}
	}
	return first
}

func newTableReview(cx *core.Scope, detection request.TableDetection) *tableReview {
	included := make([]bool, len(detection.Tables))
	for i := range included {
		included[i] = true
	}
	return &tableReview{
		detection: detection,
		included:  core.NewSignalFunc(cx, included, slices.Equal),
		table:     core.NewSignal(cx, 0), row: core.NewSignal(cx, 0), column: core.NewSignal(cx, 0),
		layout: core.NewSignal(cx, 0), values: core.NewSignal(cx, 0),
	}
}

func (e *editor) tableWorkspace(compact bool, openPreview func()) core.Node {
	cx := e.cx
	review := e.tables.GetUntracked()
	back := e.editButton(locales.BackToInput, func() { e.showResult.Set(false) })
	back.TestID = "back-to-input"
	pageLink := func(page int, label message) ui.Button {
		return e.editButton(label, func() {
			e.current.Set(page)
			if compact {
				e.showResult.Set(false)
				if openPreview != nil {
					openPreview()
				}
			}
		})
	}
	title := core.View{Class: surfaceClass + " border-b " + dividerClass,
		Style: actionRow.Merge(core.Style{Padding: core.Symmetric(8, 12)}), Children: []core.Node{back, heading(cx, locales.ResultPreview, 2)}}

	var content []core.Node
	if len(review.detection.Tables) == 0 {
		content = append(content, e.utilityHint(locales.NoTables))
	} else {
		disabled := func() bool { return e.active.Get() != idle }
		selectTable := ui.Select[int]{
			TestID: "excel-table", LabelFunc: func() string { return locales.DetectedTable(e.cx) },
			Value: review.table.Get, Disabled: disabled,
			OnChange: func(i int) {
				review.row.Set(0)
				review.column.Set(0)
				review.table.Set(i)
				e.current.Set(review.detection.Tables[i].Region.Page)
			},
			OptionsFunc: func() []ui.Option[int] {
				options := make([]ui.Option[int], len(review.detection.Tables))
				included := review.included.Get()
				for i, table := range review.detection.Tables {
					label := locales.TableOnPage(cx, i+1, table.Region.Page)
					if !included[i] {
						label = locales.ExcludedTable(cx, label)
					}
					options[i] = ui.Option[int]{Value: i, Label: label}
				}
				return options
			},
		}
		include := ui.Checkbox{
			TestID: "excel-include-table", TextFunc: func() string { return locales.IncludeTable(cx) },
			Checked: func() bool { return review.included.Get()[review.table.Get()] }, Disabled: disabled,
			OnChange: func(checked bool) {
				next := slices.Clone(review.included.GetUntracked())
				next[review.table.GetUntracked()] = checked
				e.invalidateWorkbook()
				review.included.Set(next)
			},
		}
		content = append(content, selectTable, core.Dynamic(func(_ *core.Scope) core.Node {
			table := &review.detection.Tables[review.table.Get()]
			return core.View{Style: actionRow, Children: []core.Node{
				include, pageLink(table.Region.Page, locales.ViewSourcePage), core.Show{
					When: func() bool { return table.OCR },
					Then: func(*core.Scope) core.Node { return e.utilityHint(locales.TableFromOCR) },
				},
			}}
		}), e.tableEditor(review, compact))
	}
	if review.detection.OCRUnavailable {
		content = append(content, e.utilityHint(locales.OcrUnavailable))
	}
	if len(review.detection.Missed) > 0 {
		content = append(content, heading(cx, locales.UnrecognizedAreas, 2))
		for _, region := range review.detection.Missed {
			label := func(cx *core.Scope) string {
				if region.Width == 1 && region.Height == 1 {
					return locales.Page(cx, region.Page)
				}
				return locales.UnrecognizedArea(cx, region.Page, int(math.Round(100*region.X)), int(math.Round(100*region.Y)))
			}
			content = append(content, core.View{Style: actionRow, Children: []core.Node{pageLink(region.Page, label)}})
		}
	}
	var body core.Node = core.Scroll{Style: fill, Children: []core.Node{
		core.View{Style: core.Style{Gap: 10, Padding: core.All(12)}, Children: content},
	}}
	if !compact {
		source := core.View{Class: "border-r " + dividerClass,
			Style: core.Style{Width: core.Pct(40), FlexShrink: core.NoShrink}, Children: []core.Node{e.documentPane()}}
		body = core.View{Style: fill.Merge(core.Style{Direction: core.Row}), Children: []core.Node{source, body}}
	}
	save := button(cx, locales.SaveExcel, true, func() { e.exportTables(review) })
	save.TestID = "save-excel"
	save.Disabled = func() bool { return e.active.Get() != idle || !slices.Contains(review.included.Get(), true) }
	cancel := button(cx, locales.CancelTask, false, func() {
		if e.cancelJob != nil {
			e.cancelJob()
			e.status.Set(locales.Cancelling)
		}
	})
	return core.View{TestID: "excel-review", Style: fill, Children: []core.Node{
		title, body,
		core.View{Class: surfaceClass + " border-t " + dividerClass,
			Style: actionRow.Merge(core.Style{Padding: core.Symmetric(8, 12)}), Children: []core.Node{
				core.Dynamic(func(_ *core.Scope) core.Node {
					if e.active.Get() == generating {
						return cancel
					}
					return save
				}),
				statusText(cx, e.status),
			}},
	}}
}

func (e *editor) tableEditor(review *tableReview, compact bool) core.Node {
	cx := e.cx
	activeCell := func() *request.TableCell {
		return &review.detection.Tables[review.table.GetUntracked()].Cells[review.row.GetUntracked()][review.column.GetUntracked()]
	}
	cellRef := func(row, column int) string {
		var letters [3]byte
		i := len(letters)
		for column++; column > 0; column = (column - 1) / 26 {
			i--
			letters[i] = byte('A' + (column-1)%26)
		}
		return string(letters[i:]) + strconv.Itoa(row+1)
	}
	editCell := func(update func(*request.TableCell)) {
		if e.active.GetUntracked() == idle {
			update(activeCell())
			e.invalidateWorkbook()
			review.values.Set(review.values.GetUntracked() + 1)
		}
	}
	disabled := func() bool { return e.active.Get() != idle }
	readCell := func() *request.TableCell {
		review.table.Get()
		review.row.Get()
		review.column.Get()
		review.layout.Get()
		review.values.Get()
		return activeCell()
	}
	input := ui.Input{
		TestID: "excel-cell", LabelFunc: func() string { return locales.EditCell(cx, cellRef(review.row.Get(), review.column.Get())) },
		MaxLength: request.MaxCellLength, Disabled: disabled, Multiline: true,
		Value: func() string { return readCell().Text },
		OnChange: func(text string) {
			editCell(func(cell *request.TableCell) {
				if cell.Text != text {
					cell.Text, cell.Confidence = text, nil
				}
			})
		},
	}
	jump := e.editButton(locales.NextOcrCell, func() {
		at := review.nextOCRCell()
		if e.active.GetUntracked() != idle || at.table < 0 {
			return
		}
		if review.table.GetUntracked() != at.table {
			review.row.Set(0)
			review.column.Set(0)
			review.table.Set(at.table)
		}
		review.row.Set(at.row)
		review.column.Set(at.column)
		e.current.Set(review.detection.Tables[at.table].Region.Page)
	})
	jump.TestID = "excel-next-ocr-cell"
	jump.Disabled = disabled
	reviewed := e.editButton(locales.MarkOcrCellReviewed, func() {
		if e.active.GetUntracked() == idle {
			activeCell().Confidence = nil
			review.values.Update(func(n int) int { return n + 1 })
		}
	})
	reviewed.TestID = "excel-mark-ocr-reviewed"
	reviewed.Disabled = disabled
	ocrControls := core.View{Style: actionRow, Children: []core.Node{
		core.Show{When: func() bool { return review.nextOCRCell().table >= 0 }, Then: func(*core.Scope) core.Node { return jump }},
		core.Show{When: func() bool { return needsOCRReview(*readCell()) }, Then: func(*core.Scope) core.Node {
			return core.View{Style: actionRow, Children: []core.Node{
				core.Text{Role: core.RoleStatus, ContentFunc: func() string {
					if confidence := readCell().Confidence; confidence != nil {
						return locales.OcrCellConfidence(cx, int(*confidence))
					}
					return ""
				}},
				reviewed,
			}}
		}},
	}}
	asText := ui.Checkbox{
		TestID: "excel-cell-as-text", TextFunc: func() string { return locales.ExportCellAsText(cx) }, Disabled: disabled,
		Checked:  func() bool { return readCell().AsText },
		OnChange: func(checked bool) { editCell(func(cell *request.TableCell) { cell.AsText = checked }) },
	}

	const rowsPerView = 12
	columnsPerView := 4
	if compact {
		columnsPerView = 2
	}
	browse := core.Dynamic(func(_ *core.Scope) core.Node {
		review.layout.Get()
		table := &review.detection.Tables[review.table.Get()]
		rows, columns := len(table.Cells), len(table.Cells[0])
		row, col := review.row.Get(), review.column.Get()
		r0, c0 := row/rowsPerView*rowsPerView, col/columnsPerView*columnsPerView
		r1, c1 := min(rows, r0+rowsPerView), min(columns, c0+columnsPerView)
		prevRows := e.editButton(locales.PreviousRows, func() { review.row.Set(max(0, r0-rowsPerView)) })
		nextRows := e.editButton(locales.NextRows, func() { review.row.Set(r1) })
		prevCols := e.editButton(locales.PreviousColumns, func() { review.column.Set(max(0, c0-columnsPerView)) })
		nextCols := e.editButton(locales.NextColumns, func() { review.column.Set(c1) })
		prevRows.Disabled = func() bool { return disabled() || r0 == 0 }
		nextRows.Disabled = func() bool { return disabled() || r1 == rows }
		prevCols.Disabled = func() bool { return disabled() || c0 == 0 }
		nextCols.Disabled = func() bool { return disabled() || c1 == columns }

		grid := []core.Node{
			core.Text{ContentFunc: func() string { return locales.CellRange(cx, cellRef(r0, c0), cellRef(r1-1, c1-1), rows, columns) }},
			core.View{Style: actionRow, Children: []core.Node{prevRows, nextRows, prevCols, nextCols}},
		}
		for r := r0; r < r1; r++ {
			cells := []core.Node{core.Text{Content: strconv.Itoa(r + 1), Style: core.Style{Width: core.Pt(36), FlexShrink: core.NoShrink}}}
			for c := c0; c < c1; c++ {
				label := cellRef(r, c)
				value := func() string {
					review.values.Get()
					return table.Cells[r][c].Text
				}
				cell := e.editButton(func(*core.Scope) string {
					text := strings.TrimSpace(strings.ReplaceAll(value(), "\n", " "))
					if text == "" {
						text = label
					}
					short := []rune(text)
					text = string(short[:min(len(short), 22)])
					if needsOCRReview(table.Cells[r][c]) {
						return "⚠ " + text
					}
					return text
				}, func() { review.row.Set(r); review.column.Set(c) })
				cell.TestID = "excel-cell-" + label
				cell.LabelFunc = func() string {
					review.values.Get()
					cell := table.Cells[r][c]
					if needsOCRReview(cell) {
						return locales.EditCell(cx, label) + " · " + locales.OcrCellConfidence(cx, int(*cell.Confidence))
					}
					return locales.EditCell(cx, label)
				}
				cell.Style = cell.Style.Merge(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)})
				if r == row && c == col {
					cell.Variant = ui.ButtonPrimary
				}
				cells = append(cells, cell)
			}
			grid = append(grid, core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4}, Children: cells})
		}
		return core.View{Style: core.Style{Gap: 4}, Children: grid}
	})

	changeGrid := func(horizontal, add bool) {
		if e.active.GetUntracked() != idle {
			return
		}
		table := &review.detection.Tables[review.table.GetUntracked()]
		row, column := review.row.GetUntracked(), review.column.GetUntracked()
		rows, columns := len(table.Cells), len(table.Cells[0])
		switch {
		case horizontal && add:
			for i := range table.Cells {
				table.Cells[i] = slices.Insert(table.Cells[i], column+1, request.TableCell{})
			}
			review.column.Set(column + 1)
		case horizontal && columns > 1:
			for i := range table.Cells {
				table.Cells[i] = slices.Delete(table.Cells[i], column, column+1)
			}
			review.column.Set(min(column, columns-2))
		case add:
			table.Cells = slices.Insert(table.Cells, row+1, make([]request.TableCell, columns))
			review.row.Set(row + 1)
		case !horizontal && rows > 1:
			table.Cells = slices.Delete(table.Cells, row, row+1)
			review.row.Set(min(row, rows-2))
		default:
			return
		}
		e.invalidateWorkbook()
		review.layout.Set(review.layout.GetUntracked() + 1)
	}
	removeColumn := e.editButton(locales.DeleteColumn, func() { changeGrid(true, false) })
	removeRow := e.editButton(locales.DeleteRow, func() { changeGrid(false, false) })
	addColumn := e.editButton(locales.InsertColumn, func() { changeGrid(true, true) })
	addRow := e.editButton(locales.InsertRow, func() { changeGrid(false, true) })
	size := func() (rows, columns int) {
		review.layout.Get()
		cells := review.detection.Tables[review.table.Get()].Cells
		return len(cells), len(cells[0])
	}
	removeColumn.Disabled = func() bool { _, columns := size(); return disabled() || columns <= 1 }
	removeRow.Disabled = func() bool { rows, _ := size(); return disabled() || rows <= 1 }
	addColumn.Disabled = func() bool {
		rows, columns := size()
		return disabled() || columns >= request.MaxTableColumns || rows*(columns+1) > request.MaxTableCells
	}
	addRow.Disabled = func() bool { rows, columns := size(); return disabled() || (rows+1)*columns > request.MaxTableCells }
	return core.View{Style: core.Style{Gap: 8}, Children: []core.Node{
		e.labeled(func(cx *core.Scope) string {
			return locales.EditCell(cx, cellRef(review.row.Get(), review.column.Get()))
		}, input),
		asText,
		ocrControls,
		core.View{Style: actionRow, Children: []core.Node{addRow, removeRow, addColumn, removeColumn}},
		browse,
	}}
}

func (e *editor) invalidateWorkbook() {
	e.result.GetUntracked().discard()
	e.result.Set(nil)
	e.status.Set(nil)
}

func (e *editor) exportTables(review *tableReview) {
	if e.active.GetUntracked() != idle {
		return
	}
	if e.result.GetUntracked() != nil {
		e.save()
		return
	}
	var tables []request.Table
	for i, include := range review.included.GetUntracked() {
		if include {
			tables = append(tables, review.detection.Tables[i])
		}
	}
	if len(tables) == 0 {
		return
	}
	filename := e.files.GetUntracked()[0].Name
	job, cancel := context.WithCancel(e.lifetime)
	e.cancelJob = cancel
	e.active.Set(generating)
	e.status.Set(locales.ExportingExcel)
	task := request.Task{Tool: request.PDFToExcel, Tables: tables}
	task.Progress = func(done, total int) {
		e.cx.Post(func() {
			if job.Err() == nil {
				e.status.Set(func(cx *core.Scope) string {
					return locales.ConversionProgress(cx, fmt.Sprint(done), fmt.Sprint(total))
				})
			}
		})
	}
	go func() {
		out, err := generate(job, e.lifetime, e.cache, nil, task)
		if e.lifetime.Err() != nil {
			out.discard()
			cancel()
			return
		}
		e.cx.Post(func() {
			if job.Err() != nil {
				err = job.Err()
			}
			cancel()
			e.cancelJob = nil
			e.active.Set(idle)
			if err != nil {
				out.discard()
				if errors.Is(err, context.Canceled) {
					e.status.Set(locales.TaskCancelled)
				} else {
					e.status.Set(failureMessage(err))
				}
				return
			}
			stem := strings.TrimSuffix(filename, filepath.Ext(filename))
			if stem != "" {
				out.save.Name = stem + ".xlsx"
			}
			e.result.Set(out)
			e.status.Set(nil)
			e.save()
		})
	}()
}
