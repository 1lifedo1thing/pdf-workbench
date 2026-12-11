package request

import (
	"unicode/utf16"

	"pdfworkbench/internal/document/failure"
)

const (
	PDFToExcel      Tool = "pdf-to-excel"
	InvoiceToExcel  Tool = "invoice-to-excel"
	DetectTables    Tool = "detect-pdf-tables"
	MaxInvoiceFiles      = 100

	MaxTableColumns = 16384
	MaxTableCells   = 100_000
	MaxTableBytes   = 4 << 20
	MaxCellLength   = 32767
)

type TableCell struct {
	Text       string
	AsText     bool   `json:",omitempty"`
	Confidence *uint8 `json:",omitempty"`
}

type Table struct {
	Region Region
	Cells  [][]TableCell
	OCR    bool `json:",omitempty"`
}

type TableDetection struct {
	Tables         []Table
	Missed         []Region
	OCRUnavailable bool `json:",omitempty"`
}

// TextBox uses normalized coordinates in the displayed page, like Region.
type TextBox struct {
	Text                     string
	Left, Top, Right, Bottom float64
	WordStart                bool   `json:",omitempty"`
	Confidence               *uint8 `json:",omitempty"`
}

// TableBudget bounds the preview and workbook on both sides of the worker boundary.
type TableBudget struct {
	cells, bytes int
}

func (budget *TableBudget) Add(table Table) error {
	if len(table.Cells) == 0 || len(table.Cells) > MaxTableCells ||
		len(table.Cells[0]) == 0 || len(table.Cells[0]) > MaxTableColumns {
		return failure.InvalidOptions
	}
	columns := len(table.Cells[0])
	if len(table.Cells) > (MaxTableCells-budget.cells)/columns {
		return failure.DocumentTooLarge
	}
	budget.cells += len(table.Cells) * columns
	for _, row := range table.Cells {
		if len(row) != columns {
			return failure.InvalidOptions
		}
		for _, cell := range row {
			budget.bytes += len(cell.Text)
			if budget.bytes > MaxTableBytes || (len(cell.Text) > MaxCellLength &&
				len(utf16.Encode([]rune(cell.Text))) > MaxCellLength) {
				return failure.DocumentTooLarge
			}
		}
	}
	return nil
}
