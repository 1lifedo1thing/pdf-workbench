//go:build !js

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/xuri/excelize/v2"

	"pdfworkbench/internal/document"
	"pdfworkbench/internal/document/request"
)

func TestPDFToExcelWorkspace(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	for i, row := range [][]any{{"Name", "Quantity"}, {"Apples", 12}, {"Pears", 7}} {
		start, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := book.SetSheetRow("Sheet1", start, &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := book.SetColWidth("Sheet1", "A", "B", 24); err != nil {
		t.Fatal(err)
	}
	var workbook, pdf bytes.Buffer
	if err := book.Write(&workbook); err != nil {
		t.Fatal(err)
	}
	task := request.Task{Tool: "xlsx-to-pdf", Inputs: []io.ReadSeeker{bytes.NewReader(workbook.Bytes())},
		Conversion: &request.Conversion{Name: "source.xlsx"}}
	if _, err := document.Generate(t.Context(), task, &pdf, nil, nil); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	input, output := filepath.Join(dir, "source.pdf"), filepath.Join(dir, "output.xlsx")
	if err := os.WriteFile(input, pdf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(1280, 820), nsgotest.Storage(map[string]string{languageKey: english}))
	app.PickFiles = func(nsgotest.FilePick) []core.File {
		return []core.File{{Name: "source.pdf", Path: input}}
	}
	app.SaveFile = func(nsgotest.FileSave) string { return output }
	app.Press("id:pdf-to-excel")
	app.Press("id:pick-pdf")
	app.WaitFor("id:region-preview", 15*time.Second)
	app.Press("id:generate-result")
	app.WaitFor("id:excel-cell-A1", 15*time.Second)
	app.WaitFor("id:region-preview", 15*time.Second)
	app.Press("id:excel-cell-B2")
	app.Clear("id:excel-cell")
	app.Type("id:excel-cell", "0042")
	app.Press("id:excel-cell-as-text")
	app.Press("role:button Insert row below")
	app.Type("id:excel-cell", "Added")
	app.Press("id:save-excel")
	app.WaitFor("text:File exported.", 15*time.Second)

	exported, err := excelize.OpenFile(output)
	if err != nil {
		t.Fatal(err)
	}
	defer exported.Close()
	sheet := exported.GetSheetName(0)
	for cell, want := range map[string]string{"A1": "Name", "A2": "Apples", "B2": "0042", "B3": "Added", "A4": "Pears"} {
		if got, err := exported.GetCellValue(sheet, cell); got != want || err != nil {
			t.Errorf("%s = %q, %v; want %q", cell, got, err, want)
		}
	}

	app.Resize(390, 844)
	app.Press("role:button View source page")
	app.WaitFor("id:region-preview", 10*time.Second)
	view := app.Find("id:region-preview")
	finger := app.Touch("id:region-preview", core.Point{X: 3, Y: 3})
	finger.Move(core.Point{X: view.Frame.Size.Width / 2, Y: view.Frame.Size.Height / 2})
	finger.Move(core.Point{X: view.Frame.Size.Width - 3, Y: view.Frame.Size.Height - 3})
	finger.Lift()
	app.Back()
	app.WaitFor("role:button Undo last mark", 5*time.Second)
	app.Press("id:generate-result")
	app.WaitFor("id:excel-cell-A1", 15*time.Second)
}
