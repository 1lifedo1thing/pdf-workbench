//go:build !js

package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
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
		{"images-to-pdf", ".pdf", nil},
		{"pdf-to-images", ".png", nil},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			app := nsgotest.Start(t, Root, nsgotest.Size(1280, 820), nsgotest.Storage(map[string]string{languageKey: english}))
			app.PickFiles = func(nsgotest.FilePick) []core.File {
				if c.id == "images-to-pdf" {
					return []core.File{{Name: "sample.png", Path: inputImage}}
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
		})
	}
}
