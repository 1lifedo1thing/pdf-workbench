package document

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"pdfworkbench/internal/document/limits"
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

	large, err := os.CreateTemp(t.TempDir(), "*.pdf")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { large.Close() })
	if err := large.Truncate(limits.MaxBytes); err != nil {
		t.Fatal(err)
	}
	inputs := []io.ReadSeeker{large, bytes.NewReader([]byte{0})}
	if err := Merge(ctx, inputs, io.Discard); !errors.Is(err, limits.ErrSize) {
		t.Fatalf("total size: %v", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := Merge(canceled, inputs, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func sample(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../../testdata/" + name + ".pdf")
	if err != nil {
		t.Fatal(err)
	}
	return data
}
