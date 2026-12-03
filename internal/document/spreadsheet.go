package document

import (
	"context"
	"encoding/json"
	"image"
	"image/draw"
	"io"
	"math"
	"sort"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
	"pdfworkbench/internal/ocr"
)

func detectPDFTables(ctx context.Context, task request.Task, dst io.Writer, module []byte) error {
	if task.OCRLanguage == "" {
		task.OCRLanguage = "chi_sim+eng"
	}
	switch task.OCRLanguage {
	case "chi_sim+eng", "chi_sim", "eng":
	default:
		return failure.InvalidOptions
	}
	doc, err := openPDFium(ctx, task, module)
	if err != nil {
		return err
	}
	defer doc.Close()

	targets := make(map[int][]request.Region)
	if len(task.Regions) == 0 {
		pages, err := targetPages(task.Pages, doc.PageCount())
		if err != nil {
			return err
		}
		for _, page := range pages {
			targets[page] = []request.Region{{Page: page, Width: 1, Height: 1}}
		}
	} else {
		if len(task.Regions) > 10_000 {
			return failure.InvalidOptions
		}
		for _, region := range task.Regions {
			if !validRegion(region, doc.PageCount()) {
				return failure.InvalidOptions
			}
			targets[region.Page] = append(targets[region.Page], region)
		}
	}
	pages := make([]int, 0, len(targets))
	for page := range targets {
		pages = append(pages, page)
	}
	sort.Ints(pages)

	var result request.TableDetection
	var engine ocr.Engine
	defer func() {
		if engine != nil {
			engine.Close()
		}
	}()
	budget := request.TableBudget{}
	for i, page := range pages {
		if err := ctx.Err(); err != nil {
			return err
		}
		var embedded []request.TextBox
		if !task.ForceOCR {
			embedded, err = doc.TextBoxes(ctx, page)
			if err != nil {
				return err
			}
		}

		const dpi = 200
		err = doc.WithPixels(ctx, page, dpi, func(source image.Image) error {
			size := source.Bounds().Size()
			w, h := float64(size.X), float64(size.Y)
			gray := image.NewGray(image.Rectangle{Max: size})
			draw.Draw(gray, gray.Bounds(), source, source.Bounds().Min, draw.Src)
			for _, region := range targets[page] {
				area := image.Rect(int(math.Floor(region.X*w)), int(math.Floor(region.Y*h)),
					int(math.Ceil((region.X+region.Width)*w)), int(math.Ceil((region.Y+region.Height)*h))).Intersect(gray.Bounds())
				grids := ruledGrids(ctx, gray, area)
				if err := ctx.Err(); err != nil {
					return err
				}
				boxes := tableBoxes(embedded, region, w, h)
				native, missing := collectTables(boxes, grids, page, w, h)
				if len(native) == 0 || len(missing) > 0 {
					if engine == nil && !result.OCRUnavailable {
						engine, err = ocr.Open(ctx, task.OCRLanguage)
						if err != nil {
							result.OCRUnavailable = true
						}
					}
					if engine != nil {
						scan := image.NewGray(image.Rectangle{Max: area.Size()})
						draw.Draw(scan, scan.Bounds(), gray, area.Min, draw.Src)
						eraseTableRules(scan, area.Min, grids)
						boxes, err := readTableScan(ctx, engine, scan, area, grids, dpi)
						if err != nil {
							return err
						}
						scanned, _ := collectTables(boxes, grids, page, w, h)
						for _, table := range scanned {
							if !overlapsTable(table.Region, native) {
								table.OCR = true
								native = append(native, table)
							}
						}
					}
				}
				if len(native) == 0 {
					result.Missed = append(result.Missed, region)
				} else {
					for _, gap := range missing {
						if !overlapsTable(gap, native) {
							result.Missed = append(result.Missed, gap)
						}
					}
				}
				for _, table := range native {
					if !overlapsTable(table.Region, result.Tables) {
						if err := budget.Add(table); err != nil {
							return err
						}
						result.Tables = append(result.Tables, table)
					}
				}
			}
			return ctx.Err()
		})
		if err != nil {
			return err
		}
		if task.Progress != nil {
			task.Progress(i+1, len(pages))
		}
	}
	sort.SliceStable(result.Tables, func(i, j int) bool {
		a, b := result.Tables[i].Region, result.Tables[j].Region
		if a.Page != b.Page {
			return a.Page < b.Page
		}
		if ay, by := math.Round(a.Y*200), math.Round(b.Y*200); ay != by {
			return ay < by
		}
		return a.X < b.X
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	return json.NewEncoder(dst).Encode(result)
}

func tableBoxes(src []request.TextBox, region request.Region, width, height float64) []request.TextBox {
	var boxes []request.TextBox
	for _, box := range src {
		x, y := (box.Left+box.Right)/2, (box.Top+box.Bottom)/2
		if x >= region.X && x <= region.X+region.Width && y >= region.Y && y <= region.Y+region.Height {
			box.Left, box.Right = box.Left*width, box.Right*width
			box.Top, box.Bottom = box.Top*height, box.Bottom*height
			boxes = append(boxes, box)
		}
	}
	return boxes
}

func collectTables(boxes []request.TextBox, grids []tableGrid, page int, width, height float64) ([]request.Table, []request.Region) {
	var tables []request.Table
	var missing, regions []request.Region
	for _, grid := range grids {
		region := tableRegion(page, grid.x[0], grid.y[0], grid.x[len(grid.x)-1], grid.y[len(grid.y)-1], width, height)
		regions = append(regions, region)
		if cells := grid.collect(boxes); cells != nil {
			tables = append(tables, request.Table{Region: region, Cells: cells})
		} else {
			missing = append(missing, region)
		}
	}
	outside := make([]request.TextBox, 0, len(boxes))
	for _, box := range boxes {
		x, y := (box.Left+box.Right)/(2*width), (box.Top+box.Bottom)/(2*height)
		inside := false
		for _, region := range regions {
			if x >= region.X && x <= region.X+region.Width && y >= region.Y && y <= region.Y+region.Height {
				inside = true
				break
			}
		}
		if !inside {
			outside = append(outside, box)
		}
	}
	return append(tables, whitespaceTables(outside, page, width, height)...), missing
}

func overlapsTable(area request.Region, tables []request.Table) bool {
	for _, table := range tables {
		r := table.Region
		if area.Page != r.Page {
			continue
		}
		w := min(area.X+area.Width, r.X+r.Width) - max(area.X, r.X)
		h := min(area.Y+area.Height, r.Y+r.Height) - max(area.Y, r.Y)
		if w > 0 && h > 0 && w*h >= 0.65*min(area.Width*area.Height, r.Width*r.Height) {
			return true
		}
	}
	return false
}
