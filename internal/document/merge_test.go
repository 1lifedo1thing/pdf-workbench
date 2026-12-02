package document

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"pdfworkbench/internal/document/limits"
	"pdfworkbench/internal/document/request"
)

func TestMerge(t *testing.T) {
	ctx := t.Context()
	a := sample(t, "A")
	b := sample(t, "B")

	var encrypted bytes.Buffer
	conf := model.NewAESConfiguration("test-fixture", "test-fixture-owner", 128)
	if err := api.Encrypt(ctx, bytes.NewReader(a), &encrypted, conf); err != nil {
		t.Fatal(err)
	}

	var result bytes.Buffer
	if err := Merge(ctx, []io.ReadSeeker{bytes.NewReader(b), bytes.NewReader(a)}, &result); err != nil {
		t.Fatal(err)
	}
	dims, err := api.PageDims(ctx, bytes.NewReader(result.Bytes()), nil)
	if err != nil || len(dims) != 2 || dims[0].Width != 400 || dims[1].Width != 300 {
		t.Fatalf("page order %v: %v", dims, err)
	}

	for _, input := range [][]byte{[]byte("invalid"), encrypted.Bytes()} {
		if err := Merge(ctx, []io.ReadSeeker{bytes.NewReader(a), bytes.NewReader(input)}, io.Discard); !errors.Is(err, ErrInvalidPDF) {
			t.Fatalf("invalid input: %v", err)
		}
	}
}

func TestLimitsAndCancellation(t *testing.T) {
	ctx := t.Context()
	if err := Merge(ctx, nil, io.Discard); !errors.Is(err, limits.ErrTooFew) {
		t.Fatalf("too few files: %v", err)
	}
	if err := Merge(ctx, make([]io.ReadSeeker, limits.MaxFiles+1), io.Discard); !errors.Is(err, limits.ErrTooMany) {
		t.Fatalf("too many files: %v", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	inputs := []io.ReadSeeker{bytes.NewReader(sample(t, "A")), bytes.NewReader(sample(t, "B"))}
	if err := Merge(canceled, inputs, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestLargePDF(t *testing.T) {
	// Move the cross-reference table past the former input limit. The sparse
	// gap leaves object offsets unchanged and keeps the fixture cheap to read.
	body, footer, ok := bytes.Cut(sample(t, "A"), []byte("xref\n"))
	table, _, hasStartxref := bytes.Cut(footer, []byte("startxref\n"))
	if !ok || !hasStartxref {
		t.Fatal("fixture has no cross-reference table")
	}
	large, err := os.CreateTemp(t.TempDir(), "*.pdf")
	if err != nil {
		t.Fatal(err)
	}
	defer large.Close()
	if _, err := large.Write(body); err != nil {
		t.Fatal(err)
	}
	const xrefOffset = 65 << 20
	if _, err := large.Seek(xrefOffset-1, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(large, "\nxref\n%sstartxref\n%d\n%%%%EOF\n", table, xrefOffset); err != nil {
		t.Fatal(err)
	}

	var merged bytes.Buffer
	inputs := []io.ReadSeeker{large, bytes.NewReader(sample(t, "B"))}
	if err := Merge(t.Context(), inputs, &merged); err != nil {
		t.Fatal(err)
	}
	a := markedPage{"Page A", 300, 500, 0}
	b := markedPage{"Page B", 400, 500, 0}
	assertPages(t, merged.Bytes(), a, b)

	var split bytes.Buffer
	task := request.Task{Tool: request.SplitPDF, Inputs: []io.ReadSeeker{large}}
	if err := Run(t.Context(), task, &split); err != nil {
		t.Fatal(err)
	}
	checkParts(t, split.Bytes(), []string{"part-001.pdf"}, [][]markedPage{{a}})
}

func sample(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../../testdata/" + name + ".pdf")
	if err != nil {
		t.Fatal(err)
	}
	return data
}
