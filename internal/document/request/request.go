// Package request describes PDF tasks exchanged by the app and workers.
package request

import (
	"io"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
)

type Tool string

const (
	MergePDF     Tool = "merge-pdf"
	SplitPDF     Tool = "split-pdf"
	ExtractPDF   Tool = "extract-pdf-pages"
	DeletePDF    Tool = "remove-pdf-pages"
	RotatePDF    Tool = "rotate-pdf-pages"
	ReorderPDF   Tool = "rearrange-pdf-pages"
	CompressPDF  Tool = "compress-pdf"
	WatermarkPDF Tool = "add-watermark"
	NumberPDF    Tool = "add-page-numbers"
	CropPDF      Tool = "crop-pdf"
	MetadataPDF  Tool = "change-pdf-doc-info"
	ImagesToPDF  Tool = "images-to-pdf"
	PDFToImages  Tool = "pdf-to-images"
)

// Task uses one-based original page numbers. A split point is the last
// original page in a segment. Order must be a permutation of the source.
type Task struct {
	Tool          Tool            `json:"tool"`
	Inputs        []io.ReadSeeker `json:"-"`
	Pages         []int           `json:"pages,omitempty"`
	Order         []int           `json:"order,omitempty"`
	Rotation      int             `json:"rotation,omitempty"`
	SplitPoints   []int           `json:"splitPoints,omitempty"`
	Lossless      bool            `json:"lossless,omitempty"`
	Watermark     *Watermark      `json:"watermark,omitempty"`
	Numbers       *Numbers        `json:"numbers,omitempty"`
	Crop          *Margins        `json:"crop,omitempty"`
	Metadata      *Metadata       `json:"metadata,omitempty"`
	Import        *ImageImport    `json:"import,omitempty"`
	Export        *ImageExport    `json:"export,omitempty"`
	WatermarkFont []byte          `json:"-"`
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

type Format struct {
	Name string
	MIME string
}

func (t Tool) Format() Format {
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
	case ImagesToPDF:
		name = "images"
	case PDFToImages:
		return Format{"pages.zip", "application/zip"}
	}
	return Format{name + ".pdf", "application/pdf"}
}

func (t Tool) CheckInputs(n int) error {
	if t == MergePDF {
		return limits.CheckCount(n)
	}
	switch t {
	case SplitPDF, ExtractPDF, DeletePDF, RotatePDF, ReorderPDF, CompressPDF, NumberPDF, CropPDF, MetadataPDF, PDFToImages:
		if n == 1 {
			return nil
		}
	case WatermarkPDF:
		if n == 1 || n == 2 {
			return nil
		}
	case ImagesToPDF:
		if n > limits.MaxFiles {
			return limits.ErrTooMany
		}
		if n >= 1 {
			return nil
		}
	}
	return failure.InvalidOptions
}
