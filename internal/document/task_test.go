package document

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"reflect"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
	"pdfworkbench/internal/document/request"
)

type markedPage struct {
	mark     string
	width    float64
	height   float64
	rotation int
}

func assertPages(t *testing.T, data []byte, want ...markedPage) {
	t.Helper()
	src, err := api.ReadAndValidate(t.Context(), bytes.NewReader(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	if src.PageCount != len(want) {
		t.Fatalf("got %d pages, want %d", src.PageCount, len(want))
	}
	for i, page := range want {
		dict, _, attrs, err := src.PageDict(t.Context(), i+1, false)
		if err != nil {
			t.Fatal(err)
		}
		content, err := src.PageContent(dict, i+1)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(content, []byte(page.mark)) || attrs.Rotate != page.rotation ||
			attrs.MediaBox.Width() != page.width || attrs.MediaBox.Height() != page.height {
			t.Errorf("page %d: %q, %v, rotation %d, want %+v", i+1, content, attrs.MediaBox, attrs.Rotate, page)
		}
	}
}

func runSample(t *testing.T, input []byte, task request.Task) []byte {
	t.Helper()
	task.Inputs = []io.ReadSeeker{bytes.NewReader(input)}
	var out bytes.Buffer
	if err := Run(t.Context(), task, &out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func checkParts(t *testing.T, archive []byte, names []string, pages [][]markedPage) {
	t.Helper()
	zipFile, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, file := range zipFile.File {
		got = append(got, file.Name)
	}
	if !reflect.DeepEqual(got, names) {
		t.Fatalf("ZIP entries %v, want %v", got, names)
	}
	for i, file := range zipFile.File {
		src, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(src)
		src.Close()
		if err != nil {
			t.Fatal(err)
		}
		assertPages(t, data, pages[i]...)
	}
}

func TestPageTasks(t *testing.T) {
	a, b := sample(t, "A"), sample(t, "B")
	c := bytes.Replace(bytes.Replace(a, []byte("Page A"), []byte("Page C"), 1), []byte("300 500"), []byte("340 500"), 1)
	var merged bytes.Buffer
	if err := Merge(t.Context(), []io.ReadSeeker{bytes.NewReader(a), bytes.NewReader(b), bytes.NewReader(c)}, &merged); err != nil {
		t.Fatal(err)
	}
	src := runSample(t, merged.Bytes(), request.Task{Tool: request.RotatePDF, Pages: []int{2}, Rotation: 90})
	pageA := markedPage{"Page A", 300, 500, 0}
	pageB := markedPage{"Page B", 400, 500, 90}
	pageC := markedPage{"Page C", 340, 500, 0}
	assertPages(t, src, pageA, pageB, pageC)

	t.Run("extract uses source order", func(t *testing.T) {
		assertPages(t, runSample(t, src, request.Task{Tool: request.ExtractPDF, Pages: []int{3, 1}}), pageA, pageC)
	})
	t.Run("delete keeps source order", func(t *testing.T) {
		assertPages(t, runSample(t, src, request.Task{Tool: request.DeletePDF, Pages: []int{1}}), pageB, pageC)
	})
	t.Run("rotate composes original orientation", func(t *testing.T) {
		b, c := pageB, pageC
		b.rotation, c.rotation = 0, 270
		assertPages(t, runSample(t, src, request.Task{Tool: request.RotatePDF, Pages: []int{2, 3}, Rotation: 270}), pageA, b, c)
	})
	t.Run("reorder keeps all content and attributes", func(t *testing.T) {
		assertPages(t, runSample(t, src, request.Task{Tool: request.ReorderPDF, Order: []int{3, 2, 1}}), pageC, pageB, pageA)
	})
	t.Run("split by boundary", func(t *testing.T) {
		checkParts(t, runSample(t, src, request.Task{Tool: request.SplitPDF, SplitPoints: []int{2}}),
			[]string{"part-001.pdf", "part-002.pdf"}, [][]markedPage{{pageA, pageB}, {pageC}})
	})
	t.Run("split every page", func(t *testing.T) {
		checkParts(t, runSample(t, src, request.Task{Tool: request.SplitPDF, SplitPoints: []int{2, 1}}),
			[]string{"part-001.pdf", "part-002.pdf", "part-003.pdf"}, [][]markedPage{{pageA}, {pageB}, {pageC}})
	})
	t.Run("split a single page", func(t *testing.T) {
		checkParts(t, runSample(t, a, request.Task{Tool: request.SplitPDF}), []string{"part-001.pdf"}, [][]markedPage{{pageA}})
	})
}

func TestPageTaskErrors(t *testing.T) {
	ctx := t.Context()
	a := sample(t, "A")
	var encrypted bytes.Buffer
	if err := api.Encrypt(ctx, bytes.NewReader(a), &encrypted, model.NewAESConfiguration("", "fixture-owner", 128)); err != nil {
		t.Fatal(err)
	}
	large, err := os.CreateTemp(t.TempDir(), "*.pdf")
	if err != nil {
		t.Fatal(err)
	}
	defer large.Close()
	if err := large.Truncate(limits.MaxBytes + 1); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		task  request.Task
		input io.ReadSeeker
		want  error
	}{
		{"delete all", request.Task{Tool: request.DeletePDF, Pages: []int{1}}, bytes.NewReader(a), failure.KeepOnePage},
		{"invalid page", request.Task{Tool: request.ExtractPDF, Pages: []int{2}}, bytes.NewReader(a), failure.InvalidOptions},
		{"invalid order", request.Task{Tool: request.ReorderPDF, Order: []int{1, 1}}, bytes.NewReader(a), failure.InvalidOptions},
		{"invalid boundary", request.Task{Tool: request.SplitPDF, SplitPoints: []int{1}}, bytes.NewReader(a), failure.InvalidOptions},
		{"invalid angle", request.Task{Tool: request.RotatePDF, Pages: []int{1}, Rotation: -90}, bytes.NewReader(a), failure.InvalidOptions},
		{"invalid document", request.Task{Tool: request.SplitPDF}, bytes.NewReader([]byte("bad PDF")), failure.InvalidPDF},
		{"encrypted document", request.Task{Tool: request.SplitPDF}, bytes.NewReader(encrypted.Bytes()), failure.InvalidPDF},
		{"large document", request.Task{Tool: request.SplitPDF}, large, limits.ErrSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.task.Inputs = []io.ReadSeeker{tc.input}
			var out bytes.Buffer
			if err := Run(ctx, tc.task, &out); !errors.Is(err, tc.want) || out.Len() != 0 {
				t.Fatalf("got %v and %d output bytes, want %v and no output", err, out.Len(), tc.want)
			}
		})
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	task := request.Task{Tool: request.SplitPDF, Inputs: []io.ReadSeeker{bytes.NewReader(a)}}
	if err := Run(canceled, task, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
