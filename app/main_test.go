//go:build !js

package main

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/pdfcpu/pdfcpu/pkg/api"
)

func TestLocalMergeUI(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(1280, 800), nsgotest.Storage(map[string]string{languageKey: chinese}))
	app.PickFiles = func(nsgotest.FilePick) []core.File {
		return []core.File{{Name: "A.pdf", Path: "../testdata/A.pdf"}, {Name: "B.pdf", Path: "../testdata/B.pdf"}}
	}
	out := filepath.Join(t.TempDir(), "saved.pdf")
	app.SaveFile = func(nsgotest.FileSave) string { return out }
	app.Press("id:merge-pdf")
	app.WaitForGone("id:content-header >> id:pick-pdf", time.Second)
	app.Press("id:pick-pdf")
	app.WaitFor("id:file-queue-header >> id:pick-pdf", time.Second)
	app.Press("role:button 上移")
	app.Press("id:settings")
	app.Press("id:settings-language")
	app.Press("id:settings-language-1")
	app.WaitFor("text:Appearance", time.Second)
	app.Press("id:merge-pdf")
	app.WaitFor("text:Files merge in list order. Use Move up to reorder them.", 5*time.Second)
	app.Press("id:generate-result")
	app.WaitFor("role:button Save PDF", 10*time.Second)
	app.Press("role:button Preview A.pdf")
	app.WaitFor("id:document-preview", 30*time.Second)
	app.WaitFor("text:1 / 1", time.Second)
	app.WaitFor("id:save-result", time.Second)
	app.Press("id:settings")
	app.Press("id:settings-language")
	app.Press("id:settings-language-0")
	app.Press("id:merge-pdf")
	app.WaitFor("text:合并完成，可以保存文件。", 5*time.Second)
	app.Press("role:button 保存 PDF")
	app.WaitFor("text:文件已导出。", 5*time.Second)
	dims, err := api.PageDimsFile(context.Background(), out)
	if err != nil || len(dims) != 2 || dims[0].Width != 400 || dims[1].Width != 300 {
		t.Fatalf("page order %v: %v", dims, err)
	}
}

func TestMergeMultipleBatches(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(1280, 800), nsgotest.Storage(map[string]string{languageKey: english}))
	app.PickFiles = func(nsgotest.FilePick) []core.File {
		return slices.Repeat([]core.File{{Name: "A.pdf", Path: "../testdata/A.pdf"}}, core.MaxPicked)
	}
	out := filepath.Join(t.TempDir(), "merged.pdf")
	app.SaveFile = func(nsgotest.FileSave) string { return out }
	app.Press("id:merge-pdf")
	app.Press("id:pick-pdf")
	app.WaitFor("text:This batch is full. Use Add PDFs to add more.", time.Second)

	app.PickFiles = func(nsgotest.FilePick) []core.File {
		return []core.File{{Name: "B.pdf", Path: "../testdata/B.pdf"}}
	}
	app.Press("id:file-queue-header >> id:pick-pdf")
	app.Press("id:generate-result")
	app.WaitFor("id:save-result", 10*time.Second)
	app.Press("id:save-result")
	app.WaitFor("text:File exported.", 5*time.Second)

	dims, err := api.PageDimsFile(t.Context(), out)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(dims), core.MaxPicked+1; got != want {
		t.Fatalf("merged page count = %d, want %d", got, want)
	}
	for i, dim := range dims {
		want := 300.0
		if i == core.MaxPicked {
			want = 400
		}
		if dim.Width != want {
			t.Fatalf("page %d width = %v, want %v", i+1, dim.Width, want)
		}
	}
}

func TestWorkspaceSurvivesResize(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(1280, 800), nsgotest.Storage(map[string]string{languageKey: english}))
	src := filepath.Join(t.TempDir(), "two-pages.pdf")
	if err := api.MergeCreateFile(context.Background(), []string{"../testdata/A.pdf", "../testdata/B.pdf"}, src, false, nil); err != nil {
		t.Fatal(err)
	}
	app.PickFiles = func(nsgotest.FilePick) []core.File {
		return []core.File{{Name: "two-pages.pdf", Path: src}}
	}
	app.Press("id:extract-pdf-pages")
	app.Press("id:pick-pdf")
	app.WaitFor("id:document-preview", 30*time.Second)
	app.WaitUntil(30*time.Second, func() bool { return len(app.Query("id:page-thumbnail")) == 2 })
	app.Press("role:button Preview page 2")
	app.WaitFor("text:2 / 2", time.Second)
	app.WaitFor("text:0 pages selected", time.Second)
	app.Press("role:checkbox Select page 1")
	app.Press("id:generate-result")
	app.WaitFor("id:save-result", 10*time.Second)

	for _, size := range []core.Size{{Width: 1024, Height: 768}, {Width: 320, Height: 680}, {Width: 768, Height: 390}} {
		app.Resize(size.Width, size.Height)
		if size.Width < wideWidth {
			app.WaitFor("id:export-bar >> id:save-result", time.Second)
			app.WaitFor("id:document-file >> id:pick-pdf", time.Second)
			app.Press("role:button Preview page 2")
			app.WaitFor("text:2 / 2", time.Second)
			if size.Width == 320 {
				app.Press("role:button Back to pages")
			} else {
				app.Back()
			}
		} else {
			app.WaitFor("text:2 / 2", time.Second)
		}
		app.WaitFor("role:checkbox Deselect page 1", time.Second)
		app.WaitFor("text:1 page selected", time.Second)
		app.WaitFor("id:save-result", time.Second)
	}

	app.Press("role:checkbox Deselect page 1")
	app.WaitForGone("id:save-result", time.Second)
	app.WaitFor("text:0 pages selected", time.Second)
	app.Press("role:checkbox Select page 2")
	app.Press("id:export-bar >> id:generate-result")
	app.WaitFor("id:export-bar >> id:save-result", 10*time.Second)
}

func TestSwitchToolWithOpenFiles(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844), nsgotest.Storage(map[string]string{languageKey: english}))
	app.PickFiles = func(nsgotest.FilePick) []core.File {
		return []core.File{{Name: "A.pdf", Path: "../testdata/A.pdf"}}
	}
	app.Press("id:merge-pdf")
	app.Press("id:pick-pdf")
	app.WaitFor("text:1. A.pdf", time.Second)
	app.Press("role:button All tools")
	app.WaitFor("text:Leave this tool?", time.Second)
	app.Press("role:button Keep editing")
	app.WaitFor("text:1. A.pdf", time.Second)
	app.Back()
	app.WaitFor("text:Leave this tool?", time.Second)
	app.Press("role:button Leave tool")
	app.WaitFor("id:tools-screen >> id:merge-pdf", time.Second)
	app.Press("id:extract-pdf-pages")
	app.WaitFor("role:button Choose PDF", time.Second)
	app.Back()
	app.Press("id:merge-pdf")
	app.WaitFor("text:Select at least two PDF files.", time.Second)
	app.WaitForGone("text:1. A.pdf", time.Second)
}

func TestSettingsPreserveMobileWorkspace(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(320, 740), nsgotest.Storage(map[string]string{languageKey: english}))
	app.PickFiles = func(nsgotest.FilePick) []core.File {
		return []core.File{{Name: "A.pdf", Path: "../testdata/A.pdf"}}
	}
	app.WaitFor("role:tab Tools", time.Second)
	app.Press("role:tab Settings")
	app.WaitFor("text:About", time.Second)
	app.Press("id:settings-appearance")
	app.Press("id:settings-appearance-2")
	if mode, _ := app.Storage().GetItem(appearanceKey); mode != "dark" {
		t.Fatalf("saved appearance = %q", mode)
	}
	app.Press("role:tab Tools")
	app.Press("id:merge-pdf")
	app.Press("id:pick-pdf")
	app.WaitForGone("id:tab-bar", time.Second)
	app.Press("id:preview-merge-file")
	app.WaitFor("id:document-preview", 30*time.Second)
	app.Press("role:button Back to pages")
	app.Press("id:editor-settings")
	app.WaitFor("id:settings-page", time.Second)
	app.Press("role:tab Tools")
	app.WaitFor("text:1. A.pdf", time.Second)
}
