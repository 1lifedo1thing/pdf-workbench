package document

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"unicode/utf8"

	"pdfworkbench/internal/document/request"
	"pdfworkbench/internal/ocr"
)

// OCR the cleaned page for borderless tables and multiline cells. For ruled
// grids also present the occupied cells as compact lines, where sparse entries
// such as a single digit are less likely to be dropped by page segmentation.
func readTableScan(ctx context.Context, engine ocr.Engine, scan *image.Gray, area image.Rectangle, grids []tableGrid, dpi int) ([]request.TextBox, error) {
	tsv, err := engine.Recognize(ctx, scan.Pix, scan.Rect.Dx(), scan.Rect.Dy(), dpi)
	if err != nil {
		return nil, err
	}
	boxes := make([]request.TextBox, 0)
	for _, word := range readOCRWords(tsv, scan.Rect.Dx(), scan.Rect.Dy()) {
		boxes = append(boxes, scanBox(word, area.Min))
	}

	var cells []image.Rectangle
	for _, grid := range grids {
		for c := 1; c < len(grid.x); c++ {
			for r := 1; r < len(grid.y); r++ {
				bounds := image.Rect(int(grid.x[c-1])+1, int(grid.y[r-1])+1, int(grid.x[c]), int(grid.y[r])).Sub(area.Min)
				ink := tableInk(scan, bounds.Intersect(scan.Bounds()))
				// Keep the page segmentation for tall blocks and multiline cells.
				if ink.Dx() >= 3 && ink.Dy() >= 6 && ink.Dy() <= dpi/2 && ink.Dx() <= dpi*4 {
					cells = append(cells, ink)
				}
			}
		}
	}
	const chunk = 32
	for start := 0; start < len(cells); start += chunk {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch := cells[start:min(start+chunk, len(cells))]
		boxes, err = recognizeTableCells(ctx, engine, scan, area.Min, batch, boxes, dpi)
		if err != nil {
			return nil, err
		}
	}
	return boxes, nil
}

func scanBox(word recognizedWord, offset image.Point) request.TextBox {
	x, y := offset.X+word.x, offset.Y+word.y
	return request.TextBox{Text: word.text, Left: float64(x), Top: float64(y), Right: float64(x + word.w),
		Bottom: float64(y + word.h), WordStart: true, Confidence: word.confidence}
}

func tableInk(scan *image.Gray, cell image.Rectangle) image.Rectangle {
	var ink image.Rectangle
	for y := cell.Min.Y; y < cell.Max.Y; y++ {
		offset := scan.PixOffset(cell.Min.X, y)
		for x, pixel := range scan.Pix[offset : offset+cell.Dx()] {
			if pixel < 128 {
				ink = ink.Union(image.Rect(cell.Min.X+x, y, cell.Min.X+x+1, y+1))
			}
		}
	}
	return ink
}

func recognizeTableCells(ctx context.Context, engine ocr.Engine, scan *image.Gray, origin image.Point, cells []image.Rectangle, boxes []request.TextBox, dpi int) ([]request.TextBox, error) {
	const padding = 12
	bounds := make([]image.Rectangle, len(cells))
	counts := make([]int, len(cells))
	for i, cell := range cells {
		bounds[i] = cell.Inset(-2).Add(origin)
		for _, box := range boxes {
			if tableBoxCenter(box).In(bounds[i]) {
				counts[i] += utf8.RuneCountInString(box.Text)
			}
		}
	}
	if !slices.Contains(counts, 0) {
		return boxes, nil
	}

	width, pitch := 0, 0
	for _, cell := range cells {
		width, pitch = max(width, cell.Dx()), max(pitch, cell.Dy())
	}
	pitch += padding
	packed := image.NewGray(image.Rect(0, 0, width+2*padding, len(cells)*pitch+2*padding))
	draw.Draw(packed, packed.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	for i, cell := range cells {
		at := image.Pt(padding, padding+i*pitch)
		draw.Draw(packed, image.Rectangle{Min: at, Max: at.Add(cell.Size())}, scan, cell.Min, draw.Src)
	}
	tsv, err := engine.Recognize(ctx, packed.Pix, packed.Rect.Dx(), packed.Rect.Dy(), dpi)
	if err != nil {
		return nil, err
	}
	byCell := make([][]request.TextBox, len(cells))
	for _, word := range readOCRWords(tsv, packed.Rect.Dx(), packed.Rect.Dy()) {
		y := word.y + word.h/2 - padding
		if y < 0 || y/pitch >= len(cells) {
			continue
		}
		i := y / pitch
		offset := cells[i].Min.Add(origin).Sub(image.Pt(padding, padding+i*pitch))
		byCell[i] = append(byCell[i], scanBox(word, offset))
	}
	for i, recognized := range byCell {
		if len(recognized) == 0 {
			continue
		}
		// Keep a longer entry from page recognition, which had more context.
		packedRunes := 0
		for _, box := range recognized {
			packedRunes += utf8.RuneCountInString(box.Text)
		}
		if packedRunes > counts[i] {
			kept := boxes[:0]
			for _, box := range boxes {
				if !tableBoxCenter(box).In(bounds[i]) {
					kept = append(kept, box)
				}
			}
			boxes = append(kept, recognized...)
		}
	}
	return boxes, nil
}

func tableBoxCenter(box request.TextBox) image.Point {
	return image.Pt(int((box.Left+box.Right)/2), int((box.Top+box.Bottom)/2))
}
