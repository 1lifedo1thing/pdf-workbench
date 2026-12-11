// Package request describes PDF tasks exchanged by the app and workers.
package request

import (
	"io"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
)

type Tool string

const (
	MergePDF       Tool = "merge-pdf"
	SplitPDF       Tool = "split-pdf"
	ExtractPDF     Tool = "extract-pdf-pages"
	DeletePDF      Tool = "remove-pdf-pages"
	RotatePDF      Tool = "rotate-pdf-pages"
	ReorderPDF     Tool = "rearrange-pdf-pages"
	OrganizePDF    Tool = "organize-pdf-pages"
	CompressPDF    Tool = "compress-pdf"
	WatermarkPDF   Tool = "add-watermark"
	NumberPDF      Tool = "add-page-numbers"
	CropPDF        Tool = "crop-pdf"
	MetadataPDF    Tool = "change-pdf-doc-info"
	ImagesToPDF    Tool = "images-to-pdf"
	PDFToImages    Tool = "pdf-to-images"
	ProtectPDF     Tool = "lock-pdf"
	UnlockPDF      Tool = "unlock-pdf"
	InfoPDF        Tool = "analyze-pdf"
	EmbeddedImages Tool = "extract-images"
	PDFToText      Tool = "pdf-to-txt"
	SearchPDF      Tool = "search-pdf"
	ResizePDF      Tool = "change-pdf-page-size"
	NUpPDF         Tool = "pages-per-sheet"
	BookletPDF     Tool = "create-pdf-booklet"
	HalvePDF       Tool = "halve-pdf-pages"
	FormFields     Tool = "read-form-fields"
	FillPDF        Tool = "fill-out-pdf"
	AnnotatePDF    Tool = "annotate-pdf"
	RedactPDF      Tool = "redact-pdf"
	OCRPDF         Tool = "ocr-pdf"
	PreviewImage   Tool = "preview-image"
)

// Task uses one-based original page numbers. A split point is the last
// original page in a segment. Order lists the source pages in export order.
// ReorderPDF requires every page. OrganizePDF can retain a subset and rotate
// retained pages clockwise using PageRotations keyed by original page number.
type Task struct {
	Tool   Tool            `json:"tool"`
	Inputs []io.ReadSeeker `json:"-"`
	// ImageInputs lets native imports open one source at a time. It replaces
	// Inputs when supplied for ImagesToPDF.
	ImageInputs   []func() (io.ReadSeekCloser, error) `json:"-"`
	Pages         []int                               `json:"pages,omitempty"`
	Order         []int                               `json:"order,omitempty"`
	PageRotations map[int]int                         `json:"pageRotations,omitempty"`
	Rotation      int                                 `json:"rotation,omitempty"`
	SplitPoints   []int                               `json:"splitPoints,omitempty"`
	Lossless      bool                                `json:"lossless,omitempty"`
	Watermark     *Watermark                          `json:"watermark,omitempty"`
	Numbers       *Numbers                            `json:"numbers,omitempty"`
	Crop          *Margins                            `json:"crop,omitempty"`
	Metadata      *Metadata                           `json:"metadata,omitempty"`
	Import        *ImageImport                        `json:"import,omitempty"`
	Export        *ImageExport                        `json:"export,omitempty"`
	Password      string                              `json:"password,omitempty"`
	Layout        *Layout                             `json:"layout,omitempty"`
	Fields        map[string]string                   `json:"fields,omitempty"`
	Regions       []Region                            `json:"regions,omitempty"`
	ForceOCR      bool                                `json:"forceOCR,omitempty"`
	Tables        []Table                             `json:"tables,omitempty"`
	OCRLanguage   string                              `json:"ocrLanguage,omitempty"`
	FileNames     []string                            `json:"fileNames,omitempty"`
	Language      string                              `json:"language,omitempty"`
	Conversion    *Conversion                         `json:"conversion,omitempty"`
	PreviewSide   int                                 `json:"previewSide,omitempty"`
	Progress      func(done, total int)               `json:"-"`
	WatermarkFont []byte                              `json:"-"`
}

type Watermark struct {
	Text                    string
	Image                   bool
	Position                string
	Rotation, Opacity, Size int
}

type Numbers struct {
	Position string
	Start    int
	Total    bool
}

type Margins struct{ Top, Right, Bottom, Left float64 }

// A nil field keeps the existing value. An empty string clears it.
type Metadata struct{ Title, Author, Subject, Keywords *string }

type ImageImport struct {
	Paper  string
	Margin float64
}

type ImageExport struct {
	Kind string
	DPI  int
}

type Layout struct {
	Paper         string
	Width, Height float64 // Millimeters for custom sizes.
	PerSheet      int
	Vertical      bool // Split top to bottom.
}

// Region is a normalized box in the displayed page, with the origin at the top left.
type Region struct {
	Page                int
	X, Y, Width, Height float64
	Kind, Text          string
}

type PDFInfo struct {
	Version                                             string
	PageCount                                           int
	Encrypted                                           bool
	Sizes, Fonts                                        []string
	Title, Author, Subject, Keywords, Creator, Producer string
}

type FormField struct {
	ID, Name, Kind, Value string
	Options               []string
	Locked                bool
}

type Format struct {
	Name string
	MIME string
}

func (t Tool) Format() Format {
	if _, ok := t.Conversion(); ok {
		return Format{"converted.pdf", "application/pdf"}
	}
	if _, ok := t.ImageImportKind(); ok {
		return Format{"images.pdf", "application/pdf"}
	}
	if _, ok := t.ImageExportKind(); ok {
		return Format{"pages.zip", "application/zip"}
	}
	switch t {
	case PDFToExcel:
		return Format{"tables.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"}
	case InvoiceToExcel:
		return Format{"invoices.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"}
	case PreviewImage:
		return Format{"preview.jpg", "image/jpeg"}
	case "pdf-to-html":
		return Format{"document.html", "text/html;charset=utf-8"}
	case "pdf-to-markdown":
		return Format{"document.md", "text/markdown;charset=utf-8"}
	case "pdf-to-rtf":
		return Format{"document.rtf", "application/rtf"}
	case "pdf-to-epub":
		return Format{"document.epub", "application/epub+zip"}
	}
	var name string
	switch t {
	case MergePDF:
		name = "merged"
	case SplitPDF:
		return Format{"split.zip", "application/zip"}
	case ExtractPDF:
		name = "extracted"
	case DeletePDF:
		name = "remaining"
	case RotatePDF:
		name = "rotated"
	case ReorderPDF:
		name = "reordered"
	case OrganizePDF:
		name = "organized"
	case CompressPDF:
		name = "compressed"
	case WatermarkPDF:
		name = "watermarked"
	case NumberPDF:
		name = "numbered"
	case CropPDF:
		name = "cropped"
	case MetadataPDF:
		name = "document-info"
	case EmbeddedImages:
		return Format{"embedded-images.zip", "application/zip"}
	case PDFToText:
		return Format{"text.txt", "text/plain;charset=utf-8"}
	case InfoPDF, SearchPDF, FormFields, DetectTables:
		return Format{"result.json", "application/json"}
	case ProtectPDF:
		name = "protected"
	case UnlockPDF:
		name = "unlocked"
	case ResizePDF:
		name = "resized"
	case NUpPDF:
		name = "pages-per-sheet"
	case BookletPDF:
		name = "booklet"
	case HalvePDF:
		name = "halved"
	case FillPDF:
		name = "filled"
	case AnnotatePDF:
		name = "annotated"
	case RedactPDF:
		name = "redacted"
	case OCRPDF:
		name = "searchable"
	}
	return Format{name + ".pdf", "application/pdf"}
}

func (t Tool) CheckInputs(n int) error {
	if _, ok := t.Conversion(); ok && n == 1 {
		return nil
	}
	if _, ok := t.ImageImportKind(); ok && n >= 1 {
		return nil
	}
	if _, ok := t.ImageExportKind(); ok && n == 1 {
		return nil
	}
	if _, ok := t.TextExportKind(); ok && n == 1 {
		return nil
	}
	if t == PDFToExcel && n == 0 {
		return nil
	}
	if t == InvoiceToExcel && n >= 1 && n <= MaxInvoiceFiles {
		return nil
	}
	if t == MergePDF {
		return limits.CheckCount(n)
	}
	switch t {
	case SplitPDF, ExtractPDF, DeletePDF, RotatePDF, ReorderPDF, OrganizePDF, CompressPDF, NumberPDF, CropPDF, MetadataPDF,
		ProtectPDF, UnlockPDF, InfoPDF, EmbeddedImages, PDFToText, SearchPDF, ResizePDF, NUpPDF, BookletPDF, HalvePDF,
		FormFields, FillPDF, AnnotatePDF, RedactPDF, OCRPDF, PreviewImage, DetectTables:
		if n == 1 {
			return nil
		}
	case WatermarkPDF:
		if n == 1 || n == 2 {
			return nil
		}
	}
	return failure.InvalidOptions
}

func (t Tool) Analysis() bool {
	return t == InfoPDF || t == SearchPDF || t == FormFields || t == DetectTables
}
