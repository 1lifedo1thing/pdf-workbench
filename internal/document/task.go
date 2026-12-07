package document

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/fault"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

// Run writes the requested result. Callers discard output on error.
func Run(ctx context.Context, task request.Task, dst io.Writer) (err error) {
	defer fault.Catch(&err)
	count := len(task.Inputs)
	_, imageImport := task.Tool.ImageImportKind()
	if len(task.ImageInputs) > 0 {
		if !imageImport || count != 0 {
			return failure.InvalidOptions
		}
		count = len(task.ImageInputs)
	}
	if err := task.Tool.CheckInputs(count); err != nil {
		return err
	}
	if dst == nil {
		return fmt.Errorf("%w: missing output stream", failure.Processing)
	}
	if task.Tool == request.MergePDF {
		return Merge(ctx, task.Inputs, dst)
	}
	if err := rewindInputs(ctx, task.Inputs); err != nil {
		return err
	}

	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	if imageImport {
		return importImages(ctx, task, conf, dst)
	}
	if _, imageExport := task.Tool.ImageExportKind(); imageExport {
		_, err := ExportImages(ctx, task, dst, nil)
		return err
	}
	if kind, textExport := task.Tool.TextExportKind(); textExport {
		return exportTextDocument(ctx, task, kind, dst, nil)
	}
	switch task.Tool {
	case request.ProtectPDF, request.UnlockPDF:
		return passwordPDF(ctx, task, dst)
	case request.InfoPDF:
		return inspectPDF(ctx, task.Inputs[0], conf, dst)
	case request.NUpPDF, request.BookletPDF:
		return sheetPDF(ctx, task, dst, conf)
	case request.EmbeddedImages:
		_, err := extractEmbedded(ctx, task, dst, conf)
		return err
	case request.PDFToText, request.SearchPDF:
		return exportText(ctx, task, dst, nil)
	case request.DetectTables:
		return detectPDFTables(ctx, task, dst, nil)
	case request.PDFToExcel:
		return exportSpreadsheet(ctx, task, dst)
	case request.OCRPDF:
		return recognizePDF(ctx, task, dst, nil)
	case request.RedactPDF:
		return redactPDF(ctx, task, dst, nil)
	case request.SplitPDF:
		conf.Cmd = model.SPLIT
	case request.ExtractPDF:
		conf.Cmd = model.COLLECT
	case request.DeletePDF:
		conf.Cmd = model.REMOVEPAGES
	case request.RotatePDF:
		conf.Cmd = model.ROTATE
	case request.ReorderPDF, request.OrganizePDF:
		conf.Cmd = model.COLLECT
	case request.CompressPDF:
		conf.Cmd = model.OPTIMIZE
		conf.PreserveInfoDict = true
		conf.WriteObjectStream, conf.WriteXRefStream = true, true
	case request.WatermarkPDF, request.NumberPDF:
		conf.Cmd = model.ADDWATERMARKS
	case request.CropPDF:
		conf.Cmd = model.CROP
	case request.AnnotatePDF:
		conf.Cmd = model.ADDANNOTATIONS
	case request.MetadataPDF:
		conf.PreserveInfoDict = true
	}
	src, err := api.ReadValidateAndOptimize(ctx, task.Inputs[0], conf, nil)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("%w: %w", failure.InvalidPDF, err)
	}
	if src.Encrypt != nil || src.PageCount == 0 {
		return failure.InvalidPDF
	}

	switch task.Tool {
	case request.ResizePDF, request.HalvePDF:
		return layoutPDF(ctx, task, src, dst)
	case request.FormFields:
		return readFields(ctx, src, dst)
	case request.FillPDF:
		return fillFields(ctx, src, task, dst)
	case request.AnnotatePDF:
		return addAnnotations(ctx, src, task, dst)
	case request.SplitPDF:
		return split(ctx, src, task.SplitPoints, dst)
	case request.ReorderPDF:
		if len(task.Order) != src.PageCount {
			return failure.InvalidOptions
		}
		return organizePages(ctx, src, task.Order, nil, dst)
	case request.OrganizePDF:
		return organizePages(ctx, src, task.Order, task.PageRotations, dst)
	case request.CompressPDF:
		if !task.Lossless {
			if err := compressScans(ctx, src); err != nil {
				return err
			}
		}
	case request.WatermarkPDF:
		if err := watermarkPDF(ctx, src, task); err != nil {
			return err
		}
	case request.NumberPDF:
		if err := numberPDF(ctx, src, task); err != nil {
			return err
		}
	case request.CropPDF:
		if err := cropPDF(ctx, src, task); err != nil {
			return err
		}
	case request.MetadataPDF:
		if err := editMetadata(ctx, src, task.Metadata); err != nil {
			return err
		}
	default:
		return editPages(ctx, src, task, dst)
	}
	return api.Write(ctx, src, dst, conf)
}

func editPages(ctx context.Context, src *model.Context, task request.Task, dst io.Writer) error {
	count := src.PageCount
	if len(task.Pages) == 0 || !validPages(task.Pages, count) {
		return failure.InvalidOptions
	}
	switch task.Tool {
	case request.ExtractPDF:
		pages := slices.Clone(task.Pages)
		slices.Sort(pages)
		return writePages(ctx, src, pages, dst)
	case request.DeletePDF:
		if len(task.Pages) == count {
			return failure.KeepOnePage
		}
		selected := pageSet(task.Pages)
		pages := make([]int, 0, count-len(selected))
		for page := 1; page <= count; page++ {
			if !selected[page] {
				pages = append(pages, page)
			}
		}
		return writePages(ctx, src, pages, dst)
	case request.RotatePDF:
		if task.Rotation != 90 && task.Rotation != 180 && task.Rotation != 270 {
			return failure.InvalidOptions
		}
		if err := pdfcpu.RotatePages(ctx, src, pageSet(task.Pages), task.Rotation); err != nil {
			return err
		}
		return api.Write(ctx, src, dst, src.Conf)
	}
	return failure.InvalidOptions
}

func pageSet(pages []int) types.IntSet {
	set := make(types.IntSet, len(pages))
	for _, page := range pages {
		set[page] = true
	}
	return set
}

func organizePages(ctx context.Context, src *model.Context, order []int, pageRotations map[int]int, dst io.Writer) error {
	if len(order) == 0 {
		return failure.KeepOnePage
	}
	if !validPages(order, src.PageCount) {
		return failure.InvalidOptions
	}
	if len(pageRotations) == 0 {
		return writePages(ctx, src, order, dst)
	}
	retained := pageSet(order)
	rotations := make(map[int]types.IntSet)
	for page, angle := range pageRotations {
		if !retained[page] || (angle != 90 && angle != 180 && angle != 270) {
			return failure.InvalidOptions
		}
		if rotations[angle] == nil {
			rotations[angle] = make(types.IntSet)
		}
		rotations[angle][page] = true
	}
	for angle, pages := range rotations {
		if err := pdfcpu.RotatePages(ctx, src, pages, angle); err != nil {
			return err
		}
	}
	return writePages(ctx, src, order, dst)
}

func validPages(pages []int, count int) bool {
	seen := make(map[int]bool, len(pages))
	for _, page := range pages {
		if page < 1 || page > count || seen[page] {
			return false
		}
		seen[page] = true
	}
	return true
}

func writePages(ctx context.Context, src *model.Context, pages []int, dst io.Writer) error {
	nav, err := readPageNavigation(ctx, src)
	if err != nil {
		return err
	}
	return writePagesWithNavigation(ctx, src, pages, nav, dst)
}

func writePagesWithNavigation(ctx context.Context, src *model.Context, pages []int, nav pageNavigation, dst io.Writer) error {
	result, err := nav.extract(ctx, src, pages)
	if err != nil {
		return err
	}
	if err := nav.apply(ctx, result, pages); err != nil {
		return err
	}
	if result.ApplyReducedFeatureSet() {
		// pdfcpu's split writer omits outlines and names in reduced mode.
		conf := result.Configuration.Clone()
		conf.Cmd = model.COLLECT
		result.Configuration, result.Conf = conf, conf
	}
	return api.Write(ctx, result, dst, result.Configuration)
}

func split(ctx context.Context, src *model.Context, points []int, dst io.Writer) error {
	if !validPages(points, src.PageCount-1) {
		return failure.InvalidOptions
	}
	nav, err := readPageNavigation(ctx, src)
	if err != nil {
		return err
	}
	ends := slices.Clone(points)
	slices.Sort(ends)
	ends = append(ends, src.PageCount)
	bundle := zip.NewWriter(dst)
	start := 1
	for i, end := range ends {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry, err := bundle.Create(fmt.Sprintf("part-%0*d.pdf", max(3, len(fmt.Sprint(len(ends)))), i+1))
		if err != nil {
			return err
		}
		if err := writePagesWithNavigation(ctx, src, api.PagesForPageRange(start, end), nav, entry); err != nil {
			return err
		}
		start = end + 1
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return bundle.Close()
}
