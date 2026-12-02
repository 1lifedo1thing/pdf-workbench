// Package request describes PDF tasks exchanged by the app and workers.
package request

import (
	"io"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
)

type Tool string

const (
	MergePDF   Tool = "merge-pdf"
	SplitPDF   Tool = "split-pdf"
	ExtractPDF Tool = "extract-pdf-pages"
	DeletePDF  Tool = "remove-pdf-pages"
	RotatePDF  Tool = "rotate-pdf-pages"
	ReorderPDF Tool = "rearrange-pdf-pages"
)

// Task uses one-based original page numbers. A split point is the last
// original page in a segment. Order must be a permutation of the source.
type Task struct {
	Tool        Tool            `json:"tool"`
	Inputs      []io.ReadSeeker `json:"-"`
	Pages       []int           `json:"pages,omitempty"`
	Order       []int           `json:"order,omitempty"`
	Rotation    int             `json:"rotation,omitempty"`
	SplitPoints []int           `json:"splitPoints,omitempty"`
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
	}
	return Format{name + ".pdf", "application/pdf"}
}

func (t Tool) CheckInputs(n int) error {
	if t == MergePDF {
		return limits.CheckCount(n)
	}
	switch t {
	case SplitPDF, ExtractPDF, DeletePDF, RotatePDF, ReorderPDF:
		if n == 1 {
			return nil
		}
	}
	return failure.InvalidOptions
}
