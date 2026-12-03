package conversion

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

var spreadsheetNumber = regexp.MustCompile(`^[+-]?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func ExportSpreadsheet(ctx context.Context, task request.Task, dst io.Writer) error {
	if len(task.Inputs) != 0 || dst == nil || len(task.Tables) == 0 {
		return failure.InvalidOptions
	}
	budget := request.TableBudget{}
	for _, table := range task.Tables {
		if err := budget.Add(table); err != nil {
			return err
		}
	}
	book := excelize.NewFile()
	defer book.Close()
	for i, table := range task.Tables {
		name := fmt.Sprintf("P%d Table %d", table.Region.Page, i+1)
		if len(name) > 31 || table.Region.Page < 1 {
			return failure.InvalidOptions
		}
		if i == 0 {
			if err := book.SetSheetName("Sheet1", name); err != nil {
				return err
			}
		} else if _, err := book.NewSheet(name); err != nil {
			return err
		}
		for r, row := range table.Cells {
			if err := ctx.Err(); err != nil {
				return err
			}
			for c, cell := range row {
				ref, err := excelize.CoordinatesToCellName(c+1, r+1)
				if err != nil {
					return err
				}
				plain := strings.TrimPrefix(strings.TrimPrefix(cell.Text, "+"), "-")
				digits := len(plain) - strings.Count(plain, ".")
				if !cell.AsText && digits <= 15 && spreadsheetNumber.MatchString(cell.Text) {
					number, err := strconv.ParseFloat(cell.Text, 64)
					if err != nil {
						return err
					}
					err = book.SetCellFloat(name, ref, number, -1, 64)
					if err != nil {
						return err
					}
				} else if err := book.SetCellStr(name, ref, cell.Text); err != nil {
					return err
				}
			}
		}
		if task.Progress != nil {
			task.Progress(i+1, len(task.Tables))
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := book.Write(dst); err != nil {
		return err
	}
	return ctx.Err()
}
