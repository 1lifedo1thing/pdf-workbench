package document

import (
	"context"
	"fmt"
	"io"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

type Result = request.Result

type countedOutput struct {
	io.Writer
	size int64
}

func (w *countedOutput) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.size += int64(n)
	return n, err
}

// Generate returns the download format and, for compression, the size comparison.
// reset replaces a generated output with the original when optimization cannot
// produce a smaller file. The caller owns the destination and its cleanup.
func Generate(ctx context.Context, task request.Task, dst io.Writer, reset func() error, module []byte) (Result, error) {
	if kind, ok := task.Tool.Conversion(); ok {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if kind == "" && len(task.Inputs) == 1 && task.Inputs[0] != nil {
			if err := rewindInputs(ctx, task.Inputs); err != nil {
				return Result{}, err
			}
			var head [12]byte
			n, _ := io.ReadFull(task.Inputs[0], head[:])
			if task.UseImageConversion(head[:n]) {
				return Result{Format: task.Tool.Format()}, Run(ctx, task, dst)
			}
		}
		return generateConversion(ctx, task, dst)
	}
	result := Result{Format: task.Tool.Format()}
	if kind, ok := task.Tool.TextExportKind(); ok {
		return result, exportTextDocument(ctx, task, kind, dst, module)
	}
	if _, imageExport := task.Tool.ImageExportKind(); imageExport {
		format, err := ExportImages(ctx, task, dst, module)
		result.Format = format
		return result, err
	}
	switch task.Tool {
	case request.PreviewImage:
		return result, previewImage(ctx, task, dst)
	case request.EmbeddedImages:
		if err := task.Tool.CheckInputs(len(task.Inputs)); err != nil {
			return result, err
		}
		if err := rewindInputs(ctx, task.Inputs); err != nil {
			return result, err
		}
		conf := model.NewDefaultConfiguration()
		conf.Offline = true
		partial, err := extractEmbedded(ctx, task, dst, conf)
		result.Partial = partial
		return result, err
	case request.PDFToText, request.SearchPDF:
		return result, exportText(ctx, task, dst, module)
	case request.DetectTables:
		return result, detectPDFTables(ctx, task, dst, module)
	case request.PDFToExcel:
		return result, exportSpreadsheet(ctx, task, dst)
	case request.InvoiceToExcel:
		return result, exportInvoices(ctx, task, dst, module)
	case request.OCRPDF:
		return result, recognizePDF(ctx, task, dst, module)
	case request.RedactPDF:
		return result, redactPDF(ctx, task, dst, module)
	}
	if task.Tool != request.CompressPDF {
		return result, Run(ctx, task, dst)
	}
	counted := &countedOutput{Writer: dst}
	if err := Run(ctx, task, counted); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	src := task.Inputs[0]
	size, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return result, fmt.Errorf("%w: %w", failure.ReadInput, err)
	}
	result.OriginalBytes, result.OutputBytes = size, counted.size
	if result.OutputBytes < size {
		return result, nil
	}
	result.OriginalUsed, result.OutputBytes = true, size
	if err := reset(); err != nil {
		return result, err
	}
	if err := rewindInputs(ctx, task.Inputs); err != nil {
		return result, err
	}
	// Avoid io.Copy's fast paths so large copies can be cancelled.
	buffer := make([]byte, 256<<10)
	for {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		n, err := src.Read(buffer)
		if n > 0 {
			written, writeErr := dst.Write(buffer[:n])
			if writeErr != nil {
				return result, writeErr
			}
			if written != n {
				return result, io.ErrShortWrite
			}
		}
		if err == io.EOF {
			return result, nil
		}
		if err != nil {
			return result, fmt.Errorf("%w: %w", failure.ReadInput, err)
		}
	}
}
