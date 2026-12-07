package document

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"sort"
	"strings"

	"pdfworkbench/internal/document/request"
)

type tableGrid struct {
	x, y []float64
}

type tableRule struct {
	at, start, end int
}

func tableRules(ctx context.Context, gray *image.Gray, area image.Rectangle, vertical bool) []tableRule {
	first, last := area.Min.Y, area.Max.Y
	start, end := area.Min.X, area.Max.X
	if vertical {
		first, last, start, end = start, end, first, last
	}
	minLength := max(24, (end-start)/18)
	stride, step := gray.Stride, 1
	if vertical {
		stride, step = step, stride
	}
	var rules []tableRule
	for at := first; at < last; at++ {
		if ctx.Err() != nil {
			return nil
		}
		begin, previous := start, start-4
		offset := at*stride + start*step
		for along := start; along < end; along, offset = along+1, offset+step {
			if gray.Pix[offset] >= 160 {
				continue
			}
			if along-previous > 3 {
				rules = appendTableRule(rules, at, begin, previous, minLength)
				begin = along
			}
			previous = along
		}
		rules = appendTableRule(rules, at, begin, previous, minLength)
		if len(rules) > 512 {
			return nil
		}
	}
	return rules
}

func appendTableRule(rules []tableRule, at, start, end, length int) []tableRule {
	if end-start < length {
		return rules
	}
	for i := len(rules) - 1; i >= 0 && rules[i].at >= at-3; i-- {
		r := &rules[i]
		if min(r.end, end)-max(r.start, start) >= (end-start)*3/4 {
			r.at, r.start, r.end = at, min(start, r.start), max(end, r.end)
			// Preserve scan order for the next line.
			rules[i], rules[len(rules)-1] = rules[len(rules)-1], rules[i]
			return rules
		}
	}
	return append(rules, tableRule{at, start, end})
}

func ruledGrids(ctx context.Context, gray *image.Gray, area image.Rectangle) []tableGrid {
	horizontal, vertical := tableRules(ctx, gray, area, false), tableRules(ctx, gray, area, true)
	parents := make([]int, len(horizontal)+len(vertical))
	for i := range parents {
		parents[i] = i
	}
	root := func(i int) int {
		for parents[i] != i {
			parents[i] = parents[parents[i]]
			i = parents[i]
		}
		return i
	}
	for i, h := range horizontal {
		for j, v := range vertical {
			if h.at >= v.start-4 && h.at <= v.end+4 && v.at >= h.start-4 && v.at <= h.end+4 {
				parents[root(i)] = root(len(horizontal) + j)
			}
		}
	}
	groups := make([]tableGrid, len(parents))
	for i, h := range horizontal {
		group := &groups[root(i)]
		group.y = append(group.y, float64(h.at))
	}
	for j, v := range vertical {
		group := &groups[root(len(horizontal)+j)]
		group.x = append(group.x, float64(v.at))
	}
	var grids []tableGrid
	for _, group := range groups {
		group.x, group.y = distinctRules(group.x), distinctRules(group.y)
		if len(group.x) >= 3 && len(group.y) >= 3 {
			grids = append(grids, group)
		}
	}
	return grids
}

// Remove the rules from the OCR copy only. The original geometry still
// determines the worksheet's row and column boundaries.
func eraseTableRules(scan *image.Gray, origin image.Point, grids []tableGrid) {
	for _, grid := range grids {
		const stroke = 4
		x0, x1 := int(grid.x[0])-origin.X, int(grid.x[len(grid.x)-1])-origin.X
		y0, y1 := int(grid.y[0])-origin.Y, int(grid.y[len(grid.y)-1])-origin.Y
		for _, x := range grid.x {
			at := int(x) - origin.X
			draw.Draw(scan, image.Rect(at-stroke, y0-stroke, at+stroke+1, y1+stroke+1), image.NewUniform(color.White), image.Point{}, draw.Src)
		}
		for _, y := range grid.y {
			at := int(y) - origin.Y
			draw.Draw(scan, image.Rect(x0-stroke, at-stroke, x1+stroke+1, at+stroke+1), image.NewUniform(color.White), image.Point{}, draw.Src)
		}
	}
}

func distinctRules(values []float64) []float64 {
	slices.Sort(values)
	unique := values[:0]
	for _, at := range values {
		if len(unique) == 0 || at-unique[len(unique)-1] > 4 {
			unique = append(unique, at)
		}
	}
	return unique
}

func (grid tableGrid) collect(boxes []request.TextBox) [][]request.TableCell {
	if (len(grid.x)-1)*(len(grid.y)-1) > request.MaxTableCells {
		return nil
	}
	cells := make([][]request.TableCell, len(grid.y)-1)
	group := make([][]request.TextBox, (len(grid.x)-1)*len(cells))
	for _, box := range boxes {
		x, y := (box.Left+box.Right)/2, (box.Top+box.Bottom)/2
		col := sort.SearchFloat64s(grid.x, x) - 1
		row := sort.SearchFloat64s(grid.y, y) - 1
		if row >= 0 && row < len(cells) && col >= 0 && col < len(grid.x)-1 {
			i := row*(len(grid.x)-1) + col
			group[i] = append(group[i], box)
		}
	}
	filled := 0
	for r := range cells {
		cells[r] = make([]request.TableCell, len(grid.x)-1)
		for c := range cells[r] {
			var lines []string
			boxes := group[r*(len(grid.x)-1)+c]
			for _, row := range tableLines(boxes) {
				lines = append(lines, joinTableLine(row))
			}
			cells[r][c] = request.TableCell{Text: strings.Join(lines, "\n"), Confidence: cellConfidence(boxes)}
			if len(lines) > 0 {
				filled++
			}
		}
	}
	if filled < 2 {
		return nil
	}
	return cells
}

func cellConfidence(boxes []request.TextBox) *uint8 {
	var lowest *uint8
	for _, box := range boxes {
		if box.Confidence != nil && (lowest == nil || *box.Confidence < *lowest) {
			lowest = box.Confidence
		}
	}
	return lowest
}

func tableLines(boxes []request.TextBox) [][]request.TextBox {
	center := func(b request.TextBox) float64 { return (b.Top + b.Bottom) / 2 }
	sort.SliceStable(boxes, func(i, j int) bool { return center(boxes[i]) < center(boxes[j]) })
	var rows [][]request.TextBox
	for _, box := range boxes {
		if len(rows) != 0 {
			prev := rows[len(rows)-1]
			base := prev[0]
			if center(box)-center(base) <= 0.60*max(box.Bottom-box.Top, base.Bottom-base.Top) {
				rows[len(rows)-1] = append(prev, box)
				continue
			}
		}
		rows = append(rows, []request.TextBox{box})
	}
	for _, row := range rows {
		sort.SliceStable(row, func(i, j int) bool { return row[i].Left < row[j].Left })
	}
	return rows
}

func joinTableLine(row []request.TextBox) string {
	var text strings.Builder
	for i, box := range row {
		if i != 0 {
			last := row[i-1]
			if box.WordStart && !(hanText(last.Text) && hanText(box.Text)) {
				text.WriteByte(' ')
			}
		}
		text.WriteString(box.Text)
	}
	return text.String()
}

func splitTableLine(row []request.TextBox) [][]request.TextBox {
	var spans [][]request.TextBox
	start := 0
	for i := 1; i < len(row); i++ {
		if row[i].Left-row[i-1].Right > max(6, 1.05*max(row[i].Bottom-row[i].Top, row[i-1].Bottom-row[i-1].Top)) {
			spans = append(spans, row[start:i])
			start = i
		}
	}
	return append(spans, row[start:])
}

type unruledRow struct {
	spans  [][]request.TextBox
	height float64
}

func whitespaceTables(boxes []request.TextBox, page int, width, height float64) []request.Table {
	var tables []request.Table
	var block []unruledRow
	var pending []unruledRow
	var cuts []float64

	flush := func() {
		if len(block) >= 2 {
			var cells [][]request.TableCell
			left, top, right, bottom := math.Inf(1), math.Inf(1), 0.0, 0.0
			for _, row := range block {
				groups := make([][]request.TextBox, len(cuts)+1)
				for _, span := range row.spans {
					for _, box := range span {
						left, top = min(left, box.Left), min(top, box.Top)
						right, bottom = max(right, box.Right), max(bottom, box.Bottom)
					}
					col := sort.SearchFloat64s(cuts, (span[0].Left+span[len(span)-1].Right)/2)
					groups[col] = append(groups[col], span...)
				}
				values := make([]request.TableCell, len(groups))
				for col, group := range groups {
					values[col] = request.TableCell{Text: joinTableLine(group), Confidence: cellConfidence(group)}
				}
				cells = append(cells, values)
			}
			tables = append(tables, request.Table{Region: tableRegion(page, left, top, right, bottom, width, height), Cells: cells})
		}
		block, pending, cuts = nil, nil, nil
	}
	for _, line := range tableLines(boxes) {
		spans := splitTableLine(line)
		first := line[0]
		h := first.Bottom - first.Top
		if len(block) > 0 {
			anchor := block[len(block)-1]
			previous := anchor
			if len(pending) > 0 {
				previous = pending[len(pending)-1]
			}
			gap := first.Top - previous.spans[0][0].Bottom
			// Sparse rows count once another row confirms the same columns.
			if gap > 2.5*max(h, previous.height) || !matchesTableCuts(spans, cuts, max(h, anchor.height)) ||
				(len(block)+len(pending)+1)*(len(cuts)+1) > request.MaxTableCells {
				flush()
			} else if len(spans) == 1 && alignedTableSpan(spans[0], anchor.spans, 0.7*max(h, anchor.height)) {
				pending = append(pending, unruledRow{spans, h})
				continue
			}
		}
		if len(spans) < 2 || len(spans) > request.MaxTableColumns {
			flush()
			continue
		}
		if len(block) == 0 {
			for i := 1; i < len(spans); i++ {
				prior := spans[i-1]
				cuts = append(cuts, (prior[len(prior)-1].Right+spans[i][0].Left)/2)
			}
		}
		block = append(block, pending...)
		pending = nil
		block = append(block, unruledRow{spans, h})
	}
	flush()
	return tables
}

func matchesTableCuts(spans [][]request.TextBox, cuts []float64, tolerance float64) bool {
	previous := -1
	for _, span := range spans {
		left, right := span[0].Left, span[len(span)-1].Right
		col := sort.SearchFloat64s(cuts, (left+right)/2)
		if col <= previous || (col > 0 && left < cuts[col-1]-tolerance) ||
			(col < len(cuts) && right > cuts[col]+tolerance) {
			return false
		}
		previous = col
	}
	return true
}

func tableRegion(page int, l, t, r, b, width, height float64) request.Region {
	l, t = max(0, l/width), max(0, t/height)
	r, b = min(1, r/width), min(1, b/height)
	return request.Region{Page: page, X: l, Y: t, Width: r - l, Height: b - t}
}

func alignedTableSpan(span []request.TextBox, anchors [][]request.TextBox, tolerance float64) bool {
	for _, anchor := range anchors {
		if math.Abs(span[0].Left-anchor[0].Left) <= tolerance ||
			math.Abs(span[len(span)-1].Right-anchor[len(anchor)-1].Right) <= tolerance {
			return true
		}
	}
	return false
}
