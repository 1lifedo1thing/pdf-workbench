//go:build !js

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/pdfcpu/pdfcpu/pkg/api"

	"pdfworkbench/internal/document"
)

func TestOrganizeWorkspace(t *testing.T) {
	a, err := os.ReadFile("../testdata/A.pdf")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../testdata/B.pdf")
	if err != nil {
		t.Fatal(err)
	}
	c := bytes.Replace(a, []byte("Page A"), []byte("Page C"), 1)
	var source bytes.Buffer
	if err := document.Merge(t.Context(), []io.ReadSeeker{bytes.NewReader(a), bytes.NewReader(b), bytes.NewReader(c)}, &source); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	input, output := filepath.Join(dir, "input.pdf"), filepath.Join(dir, "organized.pdf")
	if err := os.WriteFile(input, source.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(1280, 820), nsgotest.Storage(map[string]string{languageKey: english}))
	app.PickFiles = func(nsgotest.FilePick) []core.File { return []core.File{{Name: "input.pdf", Path: input}} }
	app.SaveFile = func(nsgotest.FileSave) string { return output }
	app.Press("id:organize-pdf-pages")
	app.Press("id:pick-pdf")
	app.WaitFor("role:button Preview page 3", 15*time.Second)
	app.Press("role:button Move up page 2")
	app.Press("role:button Preview page 2")
	app.Press("role:checkbox Select page 2")
	app.Press("id:organize-rotate-right")
	app.WaitFor("text:1 / 3", 5*time.Second)
	if angle := app.WaitFor("id:document-preview", 15*time.Second).Style.Transform.Rotate; angle != 90 {
		t.Fatalf("preview rotation = %v, want 90", angle)
	}
	app.Press("role:checkbox Deselect page 2")
	app.Press("role:checkbox Select page 3")
	app.Press("id:organize-delete")
	app.WaitForGone("role:button Preview page 3", 5*time.Second)
	app.Press("id:organize-undo")
	app.WaitFor("role:button Preview page 3", 5*time.Second)
	app.Press("id:organize-delete")
	app.Resize(390, 844)
	app.Press("id:generate-result")
	app.WaitFor("id:save-result", 15*time.Second)
	app.Press("id:save-result")
	app.WaitFor("text:File exported.", 5*time.Second)
	f, err := os.Open(output)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := api.ReadAndValidate(t.Context(), f, nil)
	if err != nil {
		t.Fatal(err)
	}
	if doc.PageCount != 2 {
		t.Fatalf("exported %d pages, want 2", doc.PageCount)
	}
	for i, want := range []struct {
		text  string
		angle int
	}{{"Page B", 90}, {"Page A", 0}} {
		page, _, attrs, err := doc.PageDict(t.Context(), i+1, false)
		if err != nil {
			t.Fatal(err)
		}
		content, err := doc.PageContent(page, i+1)
		if err != nil || !bytes.Contains(content, []byte(want.text)) || attrs.Rotate != want.angle {
			t.Fatalf("page %d = %q rotated %d, want %+v (%v)", i+1, content, attrs.Rotate, want, err)
		}
	}
}
