package document

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"reflect"
	"testing"

	"github.com/xuri/excelize/v2"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
	"pdfworkbench/internal/preview"
)

const tableContent = `0 G 1 w
20 285 m 280 285 l 20 250 m 280 250 l 20 215 m 280 215 l 20 180 m 280 180 l S
20 180 m 20 285 l 150 180 m 150 285 l 280 180 m 280 285 l S
BT /F1 16 Tf 34 263 Td (Item) Tj 132 0 Td (Amount) Tj ET
BT /F1 16 Tf 34 228 Td (Apples) Tj 132 0 Td (12.5) Tj ET
BT /F1 16 Tf 34 193 Td (ID 7) Tj ET
BT /F1 12 Tf 20 130 Td (Outside the table) Tj ET`

const unruledContent = `BT /F1 14 Tf 32 150 Td (Name) Tj 130 0 Td (Quantity) Tj ET
BT /F1 14 Tf 32 130 Td (Pears) Tj ET
BT /F1 14 Tf 32 110 Td (Oranges) Tj 130 0 Td (9) Tj ET`

func tableTestPDF(content, pageOptions string) []byte {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 320] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R " + pageOptions + " >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
	}
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	var offsets []int
	for i, object := range objects {
		offsets = append(offsets, pdf.Len())
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := pdf.Len()
	fmt.Fprintln(&pdf, "xref\n0 6\n0000000000 65535 f ")
	for _, offset := range offsets {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)
	return pdf.Bytes()
}

func TestDetectPDFTables(t *testing.T) {
	input := tableTestPDF(tableContent+
		"\nq 1 0 0 1 0 -80 cm\n"+unruledContent+"\nQ", "")
	ruled := [][]string{{"Item", "Amount"}, {"Apples", "12.5"}, {"ID 7", ""}}
	unruled := [][]string{{"Name", "Quantity"}, {"Pears", ""}, {"Oranges", "9"}}
	check := func(t *testing.T, data []byte, expected ...[][]string) request.TableDetection {
		t.Helper()
		var detection request.TableDetection
		if err := json.Unmarshal(data, &detection); err != nil {
			t.Fatal(err)
		}
		var values [][][]string
		for _, table := range detection.Tables {
			var rows [][]string
			for _, row := range table.Cells {
				var cells []string
				for _, cell := range row {
					cells = append(cells, cell.Text)
				}
				rows = append(rows, cells)
			}
			values = append(values, rows)
		}
		if !reflect.DeepEqual(values, expected) {
			t.Fatalf("tables = %#v, want %#v (missed: %+v)", values, expected, detection.Missed)
		}
		return detection
	}

	t.Run("multiple tables and blank cells", func(t *testing.T) {
		result := check(t, runSample(t, input, request.Task{Tool: request.DetectTables}), ruled, unruled)
		if result.Tables[0].Cells[0][0].Confidence != nil {
			t.Fatal("embedded text should have no OCR score")
		}
	})
	t.Run("displayed coordinates with crop and rotation", func(t *testing.T) {
		pdf := tableTestPDF("q 0 1 -1 0 300 0 cm\n"+tableContent+"\nQ", "/CropBox [6 12 278 300] /Rotate 90")
		task := request.Task{Tool: request.DetectTables, Regions: []request.Region{{Page: 1, X: .01, Y: .01, Width: .95, Height: .43}}}
		check(t, runSample(t, pdf, task), ruled)
	})
	t.Run("scan", func(t *testing.T) {
		pdf := tableTestPDF(tableContent, "")
		doc, err := preview.Open(t.Context(), bytes.NewReader(pdf), int64(len(pdf)))
		if err != nil {
			t.Fatal(err)
		}
		defer doc.Close()
		var raster bytes.Buffer
		if err := doc.WithPixels(t.Context(), 1, 200, func(pixels image.Image) error {
			return png.Encode(&raster, pixels)
		}); err != nil {
			t.Fatal(err)
		}
		var scanned bytes.Buffer
		err = Run(t.Context(), request.Task{
			Tool:   request.ImagesToPDF,
			Inputs: []io.ReadSeeker{bytes.NewReader(raster.Bytes())},
			Import: &request.ImageImport{Paper: "A4"},
		}, &scanned)
		if err != nil {
			t.Fatal(err)
		}
		result := check(t, runSample(t, scanned.Bytes(), request.Task{
			Tool: request.DetectTables, OCRLanguage: "eng",
		}), ruled)
		if !result.Tables[0].OCR {
			t.Fatal("expected the table to be marked as OCR")
		}
		if cell := result.Tables[0].Cells[0][0]; cell.Confidence == nil || *cell.Confidence > 100 {
			t.Fatalf("recognized cell is missing a valid confidence score: %+v", cell)
		}
	})
}

func TestOCRCellUsesLowestWordConfidence(t *testing.T) {
	tsv := "5\t1\t1\t1\t1\t1\t2\t2\t8\t8\t97.12\t你\n" +
		"5\t1\t1\t1\t1\t2\t11\t2\t8\t8\t0.40\t好\n" +
		"5\t1\t1\t1\t2\t1\t2\t23\t8\t8\t-1\tID\n"
	words := readOCRWords(tsv, 40, 40)
	if len(words) != 2 || words[0].text != "你好" {
		t.Fatalf("unexpected OCR words %+v", words)
	}
	boxes := []request.TextBox{scanBox(words[0], image.Point{}), scanBox(words[1], image.Point{})}
	cells := (tableGrid{x: []float64{0, 40}, y: []float64{0, 20, 40}}).collect(boxes)
	if len(cells) != 2 || cells[0][0].Confidence == nil || *cells[0][0].Confidence != 0 ||
		cells[1][0].Confidence != nil {
		t.Fatalf("unexpected cell confidence %+v", cells)
	}
}

func TestPDFTableDetectionScope(t *testing.T) {
	input := tableTestPDF(tableContent, "")
	var mixed bytes.Buffer
	if err := Merge(t.Context(), []io.ReadSeeker{bytes.NewReader(input), bytes.NewReader(sample(t, "A"))}, &mixed); err != nil {
		t.Fatal(err)
	}
	detect := func(ctx context.Context, data []byte, task request.Task) (request.TableDetection, error) {
		task.Tool = request.DetectTables
		task.Inputs = []io.ReadSeeker{bytes.NewReader(data)}
		var out bytes.Buffer
		if _, err := Generate(ctx, task, &out, nil, nil); err != nil {
			return request.TableDetection{}, err
		}
		var result request.TableDetection
		err := json.Unmarshal(out.Bytes(), &result)
		return result, err
	}
	result, err := detect(t.Context(), mixed.Bytes(), request.Task{OCRLanguage: "eng"})
	if err != nil || len(result.Tables) != 1 || len(result.Missed) != 1 || result.Missed[0].Page != 2 {
		t.Fatalf("mixed result: %+v, %v", result, err)
	}
	result, err = detect(t.Context(), mixed.Bytes(), request.Task{Pages: []int{2}, OCRLanguage: "eng"})
	if err != nil || len(result.Tables) != 0 || len(result.Missed) != 1 || result.Missed[0].Page != 2 {
		t.Fatalf("selected page: %+v, %v", result, err)
	}
	result, err = detect(t.Context(), mixed.Bytes(), request.Task{
		Pages: []int{2}, Regions: []request.Region{{Page: 1, X: .05, Y: .09, Width: .90, Height: .37}},
	})
	if err != nil || len(result.Tables) != 1 || result.Tables[0].Region.Page != 1 || len(result.Missed) != 0 {
		t.Fatalf("selected region: %+v, %v", result, err)
	}
	_, err = detect(t.Context(), []byte("not a PDF"), request.Task{})
	if !errors.Is(err, failure.InvalidPDF) {
		t.Fatalf("invalid PDF: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err = detect(ctx, mixed.Bytes(), request.Task{Progress: func(_, _ int) { cancel() }})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled detection: %v", err)
	}
}

func TestExportSpreadsheetTypes(t *testing.T) {
	var data bytes.Buffer
	task := request.Task{Tool: request.PDFToExcel, Tables: []request.Table{
		{Region: request.Region{Page: 1}, Cells: [][]request.TableCell{
			{{Text: "12.50"}, {Text: "007"}, {Text: "1234567890123456"}, {Text: "=2+2"}, {Text: "2026-12-03"}, {Text: "42", AsText: true}},
		}},
		{Region: request.Region{Page: 3}, Cells: [][]request.TableCell{{{Text: "已修改"}}}},
	}}
	result, err := Generate(t.Context(), task, &data, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Format.MIME != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("unexpected format: %+v", result.Format)
	}
	book, err := excelize.OpenReader(&data)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	if got := book.GetSheetList(); !reflect.DeepEqual(got, []string{"P1 Table 1", "P3 Table 2"}) {
		t.Fatalf("sheets: %v", got)
	}
	for i, expected := range []string{"12.5", "007", "1234567890123456", "=2+2", "2026-12-03", "42"} {
		ref, _ := excelize.CoordinatesToCellName(i+1, 1)
		value, err := book.GetCellValue("P1 Table 1", ref)
		if err != nil || value != expected {
			t.Fatalf("%s = %q, %v; want %q", ref, value, err, expected)
		}
		kind, err := book.GetCellType("P1 Table 1", ref)
		if err != nil || (kind == excelize.CellTypeSharedString) != (i != 0) {
			t.Fatalf("%s type = %v, %v", ref, kind, err)
		}
	}
}
