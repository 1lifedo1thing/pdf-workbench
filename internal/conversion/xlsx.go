package conversion

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/xuri/excelize/v2"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

const maxCells = 150_000

type cellRange struct{ left, top, right, bottom int }

func readRange(value string) (cellRange, error) {
	start, end, ok := strings.Cut(strings.ReplaceAll(value, "$", ""), ":")
	if !ok {
		end = start
	}
	x1, y1, err := excelize.CellNameToCoordinates(start)
	if err != nil {
		return cellRange{}, err
	}
	x2, y2, err := excelize.CellNameToCoordinates(end)
	if err != nil || x1 > x2 || y1 > y2 {
		return cellRange{}, failure.InvalidDocument
	}
	return cellRange{x1, y1, x2, y2}, nil
}

func printRange(book *excelize.File, sheet string, rows [][]string, metadata sheetPrintData) (cellRange, error) {
	for _, name := range book.GetDefinedName() {
		if !strings.EqualFold(name.Name, "_xlnm.Print_Area") {
			continue
		}
		prefix, ref, found := strings.Cut(name.RefersTo, "!")
		if !found {
			continue
		}
		owner := strings.ReplaceAll(strings.Trim(strings.TrimPrefix(prefix, "="), "'"), "''", "'")
		if sheet == owner || sheet == name.Scope {
			return readRange(ref)
		}
	}
	result := cellRange{left: 1, top: 1, right: max(1, metadata.cols), bottom: max(1, len(rows), metadata.rows)}
	for _, row := range rows {
		result.right = max(result.right, len(row))
	}
	return result, nil
}

func renderXLSX(ctx context.Context, src io.ReaderAt, length int64, files map[string]*zip.File, chosen string, dst io.Writer, font []byte, progress func(int, int), warnings map[request.ConversionWarning]bool) error {
	book, err := excelize.OpenReader(contextReader{ctx, io.NewSectionReader(src, 0, length)}, excelize.Options{
		UnzipSizeLimit: maxExpanded, UnzipXMLSizeLimit: maxExpanded,
	})
	if err != nil {
		return err
	}
	defer book.Close()
	names := book.GetSheetList()
	if chosen != "" {
		if !slices.Contains(names, chosen) {
			return failure.InvalidOptions
		}
		names = []string{chosen}
	} else {
		names = slices.DeleteFunc(names, func(sheet string) bool {
			visible, err := book.GetSheetVisible(sheet)
			return err == nil && !visible
		})
	}
	if len(names) == 0 {
		return failure.InvalidDocument
	}
	paths, err := workbookParts(ctx, files)
	if err != nil {
		return err
	}
	l, err := newLayout(ctx, font, warnings)
	if err != nil {
		return err
	}
	warnings[request.LayoutChanged] = true
	budget := maxCells
	for i, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		metadata, err := readSheetPrintData(ctx, files[paths[name]])
		if err != nil {
			return fmt.Errorf("worksheet %q: %w", name, err)
		}
		if err := l.sheet(book, name, metadata, &budget); err != nil {
			return fmt.Errorf("worksheet %q: %w", name, err)
		}
		if progress != nil {
			progress(i+1, len(names))
		}
	}
	return l.write(dst)
}

func (l *layout) sheet(book *excelize.File, name string, metadata sheetPrintData, budget *int) error {
	iter, err := book.Rows(name)
	if err != nil {
		return err
	}
	defer iter.Close()
	var rows [][]string
	for iter.Next() {
		if err := l.ctx.Err(); err != nil {
			return err
		}
		columns, err := iter.Columns()
		if err != nil {
			return err
		}
		rows = append(rows, columns)
		if len(rows) > maxCells {
			return failure.DocumentTooLarge
		}
	}
	if err := iter.Error(); err != nil {
		return err
	}
	area, err := printRange(book, name, rows, metadata)
	if err != nil {
		return err
	}
	cols, rowCount := area.right-area.left+1, area.bottom-area.top+1
	cells := int64(cols) * int64(rowCount)
	if cells > int64(*budget) {
		return failure.DocumentTooLarge
	}
	*budget -= int(cells)
	print, err := book.GetPageLayout(name)
	if err != nil {
		return err
	}
	l.width, l.height = pageWidth, pageHeight
	if print.Orientation != nil && *print.Orientation == "landscape" {
		l.width, l.height = pageHeight, pageWidth
	}
	xs := make([]float64, cols+1)
	for i := range cols {
		col, err := excelize.ColumnNumberToName(i + area.left)
		if err != nil {
			return err
		}
		width, err := book.GetColWidth(name, col)
		if err != nil {
			return err
		}
		xs[i+1] = xs[i] + max(20, min(400, width*5.25+4))
	}
	scale := min(1, (l.width-2*margin)/xs[cols])
	if scale < .25 {
		return failure.DocumentTooLarge
	}
	for i := range xs {
		xs[i] = xs[i]*scale + margin
	}
	merges, err := sheetMerges(book, name, area)
	if err != nil {
		return err
	}
	if err := l.page(); err != nil {
		return err
	}
	if err := l.paragraph(name, 15, 0); err != nil {
		return err
	}
	l.y += 6

	size := min(10.0, 10*scale)
	lineHeight := size * 1.35
	for row := area.top; row <= area.bottom; {
		if err := l.ctx.Err(); err != nil {
			return err
		}
		blockEnd := row
		for y := row; y <= blockEnd; y++ {
			for _, merge := range merges[y] {
				blockEnd = max(blockEnd, merge.bottom)
			}
		}
		type placedCell struct {
			r     cellRange
			lines []string
		}
		var placed []placedCell
		heights := make([]float64, blockEnd-row+2)
		for y := row; y <= blockEnd; y++ {
			height, err := book.GetRowHeight(name, y)
			if err != nil {
				return err
			}
			heights[y-row+1] = max(lineHeight+4*scale, height*scale)
			for col := area.left; col <= area.right; {
				cell := cellRange{col, y, col, y}
				if merge, ok := merges[y][col]; ok {
					col = merge.right + 1
					if y != merge.top {
						continue
					}
					cell = merge
				} else {
					col++
				}
				value := ""
				if y <= len(rows) && cell.left <= len(rows[y-1]) {
					value = rows[y-1][cell.left-1]
				}
				if value == "" && metadata.missing[cell.left+excelize.MaxColumns*(y-1)] {
					ref, _ := excelize.CoordinatesToCellName(cell.left, y)
					formula, err := book.GetCellFormula(name, ref)
					if err != nil {
						return err
					}
					l.warnings[request.MissingFormulaResult] = true
					value = "=" + formula
				}
				inner := xs[cell.right-area.left+1] - xs[cell.left-area.left] - 4*scale
				lines, err := l.lines(value, size, inner)
				if err != nil {
					return err
				}
				delta := max(0, float64(len(lines))*lineHeight+4*scale-heights[y-row+1])
				heights[y-row+1] += delta
				placed = append(placed, placedCell{cell, lines})
			}
		}
		for i := 1; i < len(heights); i++ {
			heights[i] += heights[i-1]
		}
		blockHeight := heights[len(heights)-1]
		if math.IsNaN(blockHeight) || blockHeight > l.height-2*margin {
			return failure.DocumentTooLarge
		}
		if row > area.top && metadata.breaks[row-1] {
			if err := l.page(); err != nil {
				return err
			}
		}
		if err := l.ensureSpace(blockHeight); err != nil {
			return err
		}
		l.pdf.SetLineWidth(.25)
		for _, cell := range placed {
			x := xs[cell.r.left-area.left]
			y := l.y + heights[cell.r.top-row]
			l.pdf.RectFromUpperLeft(x, y, xs[cell.r.right-area.left+1]-x, heights[cell.r.bottom-row+1]-heights[cell.r.top-row])
			for i, line := range cell.lines {
				if err := l.line(line, x+2*scale, y+2*scale+float64(i)*lineHeight, lineHeight); err != nil {
					return err
				}
			}
		}
		l.y += blockHeight
		row = blockEnd + 1
	}
	return nil
}

func sheetMerges(book *excelize.File, name string, area cellRange) (map[int]map[int]cellRange, error) {
	merges, err := book.GetMergeCells(name, true)
	if err != nil {
		return nil, err
	}
	rows := make(map[int]map[int]cellRange)
	for _, item := range merges {
		r, err := readRange(item.GetStartAxis() + ":" + item.GetEndAxis())
		if err != nil {
			return nil, err
		}
		if r.bottom < area.top || r.right < area.left || r.top > area.bottom || r.left > area.right {
			continue
		}
		r = cellRange{max(r.left, area.left), max(r.top, area.top), min(r.right, area.right), min(r.bottom, area.bottom)}
		for y := r.top; y <= r.bottom; y++ {
			if rows[y] == nil {
				rows[y] = make(map[int]cellRange)
			}
			for x := r.left; x <= r.right; x++ {
				if _, duplicate := rows[y][x]; duplicate {
					return nil, failure.InvalidDocument
				}
				rows[y][x] = r
			}
		}
	}
	return rows, nil
}

type sheetPrintData struct {
	cols, rows int
	missing    map[int]bool
	breaks     map[int]bool
}

func workbookParts(ctx context.Context, files map[string]*zip.File) (map[string]string, error) {
	const part = "xl/workbook.xml"
	data, err := readFile(ctx, files[part], maxText)
	if err != nil {
		return nil, err
	}
	targets, err := packageRelationships(ctx, files, part)
	if err != nil {
		return nil, err
	}
	var workbook struct {
		Sheets []struct {
			Name  string     `xml:"name,attr"`
			Attrs []xml.Attr `xml:",any,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal(data, &workbook); err != nil {
		return nil, err
	}
	result := make(map[string]string, len(workbook.Sheets))
	for _, sheet := range workbook.Sheets {
		result[sheet.Name] = targets[relatedID(sheet.Attrs)]
	}
	return result, nil
}

func readSheetPrintData(ctx context.Context, file *zip.File) (sheetPrintData, error) {
	data := sheetPrintData{missing: make(map[int]bool), breaks: make(map[int]bool)}
	if file == nil {
		return data, failure.InvalidDocument
	}
	reader, err := file.Open()
	if err != nil {
		return data, err
	}
	defer reader.Close()
	decoder := xml.NewDecoder(contextReader{ctx, reader})
	var cells int
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return data, nil
		}
		if err != nil {
			return data, err
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "c":
			cells++
			if cells > maxCells {
				return data, failure.DocumentTooLarge
			}
			var cell struct {
				Address string    `xml:"r,attr"`
				Type    string    `xml:"t,attr"`
				Value   *string   `xml:"v"`
				Formula *struct{} `xml:"f"`
				Inline  *struct{} `xml:"is"`
			}
			if err := decoder.DecodeElement(&cell, &start); err != nil {
				return data, err
			}
			if cell.Address == "" || (cell.Value == nil && cell.Formula == nil && cell.Inline == nil) {
				continue
			}
			col, row, err := excelize.CellNameToCoordinates(cell.Address)
			if err != nil {
				return data, err
			}
			data.cols, data.rows = max(data.cols, col), max(data.rows, row)
			if cell.Formula != nil && (cell.Value == nil || (*cell.Value == "" && cell.Type != "str")) {
				data.missing[col+excelize.MaxColumns*(row-1)] = true
			}
		case "rowBreaks":
			var breaks struct {
				Rows []struct {
					After  int  `xml:"id,attr"`
					Manual bool `xml:"man,attr"`
				} `xml:"brk"`
			}
			if err := decoder.DecodeElement(&breaks, &start); err != nil {
				return data, err
			}
			for _, marker := range breaks.Rows {
				if marker.Manual {
					data.breaks[marker.After] = true
				}
			}
		}
	}
}
