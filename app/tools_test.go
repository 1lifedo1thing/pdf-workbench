//go:build !js

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func TestNewToolWorkspaces(t *testing.T) {
	dir := t.TempDir()
	inputImage := filepath.Join(dir, "sample.png")
	img, err := os.Create(inputImage)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(img, image.NewNRGBA(image.Rect(0, 0, 20, 10))); err != nil {
		t.Fatal(err)
	}
	if err := img.Close(); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		id, extension string
		setup         func(*nsgotest.App)
	}{
		{"compress-pdf", ".pdf", nil},
		{"add-watermark", ".pdf", func(app *nsgotest.App) { app.Type("id:watermark-text", "机密 Draft") }},
		{"add-page-numbers", ".pdf", nil},
		{"crop-pdf", ".pdf", func(app *nsgotest.App) {
			app.WaitFor("id:crop-boundary", 15*time.Second)
			app.Clear("id:crop-top")
			app.Type("id:crop-top", "10\n")
		}},
		{"change-pdf-doc-info", ".pdf", func(app *nsgotest.App) {
			app.Press("id:meta-title")
			app.Press("id:meta-title-1")
			app.Type("id:meta-title-value", "New title")
		}},
		{"images-to-pdf", ".pdf", func(app *nsgotest.App) { app.Press("id:file-queue-header >> id:pick-pdf") }},
		{"pdf-to-images", ".png", nil},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			app := nsgotest.Start(t, Root, nsgotest.Size(1280, 820), nsgotest.Storage(map[string]string{languageKey: english}))
			var imageBatch int
			app.PickFiles = func(pick nsgotest.FilePick) []core.File {
				if c.id == "images-to-pdf" {
					if pick.Limit != core.MaxPicked {
						t.Errorf("image picker limit = %d, want %d", pick.Limit, core.MaxPicked)
					}
					imageBatch++
					count := core.MaxPicked
					if imageBatch == 2 {
						count = 5
					}
					files := make([]core.File, count)
					for i := range files {
						files[i] = core.File{Name: fmt.Sprintf("batch-%d-image-%d.png", imageBatch, i+1), Path: inputImage}
					}
					return files
				}
				return []core.File{{Name: "A.pdf", Path: "../testdata/A.pdf"}}
			}
			file := filepath.Join(dir, c.id+c.extension)
			app.SaveFile = func(destination nsgotest.FileSave) string { return file }

			app.Press("id:" + c.id)
			app.Press("id:pick-pdf")
			if c.id != "images-to-pdf" {
				app.WaitFor("id:document-preview", 15*time.Second)
			}
			if c.setup != nil {
				c.setup(app)
			}
			app.Press("id:generate-result")
			app.WaitFor("id:save-result", 15*time.Second)
			app.Press("id:save-result")
			app.WaitFor("text:File exported.", 5*time.Second)
			if data, err := os.ReadFile(file); err != nil || len(data) == 0 {
				t.Fatalf("save result: %d bytes, %v", len(data), err)
			}
			if c.id == "images-to-pdf" {
				pages, err := api.PageCountFile(t.Context(), file)
				if err != nil || pages != core.MaxPicked+5 {
					t.Fatalf("exported %d pages, want %d: %v", pages, core.MaxPicked+5, err)
				}
			}
		})
	}
}

func TestSearchAndRedactionWorkspaces(t *testing.T) {
	t.Run("search", func(t *testing.T) {
		input, err := os.ReadFile("../testdata/A.pdf")
		if err != nil {
			t.Fatal(err)
		}
		conf := model.NewDefaultConfiguration()
		conf.Offline = true
		var combined bytes.Buffer
		inputs := []io.ReadSeeker{bytes.NewReader(input), bytes.NewReader(input)}
		if err := api.MergeRaw(t.Context(), inputs, &combined, false, conf); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "multi.pdf")
		if err := os.WriteFile(path, combined.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		app := nsgotest.Start(t, Root, nsgotest.Size(1280, 820), nsgotest.Storage(map[string]string{languageKey: english}))
		app.PickFiles = func(nsgotest.FilePick) []core.File {
			return []core.File{{Name: "multi.pdf", Path: path}}
		}
		app.Press("id:search-pdf")
		app.Press("id:pick-pdf")
		app.WaitFor("id:search-query", 15*time.Second)
		app.Type("id:search-query", "page a")
		app.Press("role:button Find matches")
		app.WaitFor("role:button multi.pdf · Page 2", 5*time.Second)
		app.WaitFor("role:button multi.pdf · Page 2 >> text:Page A", 5*time.Second)
		app.Press("role:button multi.pdf · Page 2")
		app.WaitFor("text:2 / 2", 5*time.Second)
	})

	t.Run("redact", func(t *testing.T) {
		app := nsgotest.Start(t, Root, nsgotest.Size(1280, 820), nsgotest.Storage(map[string]string{languageKey: english}))
		app.PickFiles = func(nsgotest.FilePick) []core.File {
			return []core.File{{Name: "A.pdf", Path: "../testdata/A.pdf"}}
		}
		app.Press("id:redact-pdf")
		app.Press("id:pick-pdf")
		app.WaitFor("id:region-preview", 15*time.Second)
		app.Drag("id:region-preview", core.Point{X: 30, Y: 20}, core.Point{X: 70, Y: 55}, core.Point{X: 100, Y: 90})
		app.WaitFor("role:button Undo last mark", 5*time.Second)
		app.Press("id:generate-result")
		app.WaitFor("id:save-result", 15*time.Second)
	})
}
