//go:build !js

package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"pdfworkbench/internal/document"
)

func TestToolFavorites(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(1280, 820), nsgotest.Storage(map[string]string{
		languageKey: english, favoritesKey: `["txt-to-pdf"]`,
	}))
	app.WaitFor("text:Favorites", 5*time.Second)
	app.Press("id:txt-to-pdf")
	app.WaitFor("role:button Remove from favorites", 5*time.Second)
	app.Press("id:toggle-favorite")
	app.WaitFor("role:button Add to favorites", 5*time.Second)
	app.Press("id:toggle-favorite")
	app.WaitFor("text:Favorites", 5*time.Second)
	app.WaitFor("role:button Remove from favorites", 5*time.Second)
}

func TestLegacyReorderFavoriteOpensOrganizer(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(1280, 820), nsgotest.Storage(map[string]string{
		languageKey: english, favoritesKey: `["rearrange-pdf-pages","merge-pdf","organize-pdf-pages"]`,
	}))
	app.WaitFor("text:Favorites", 5*time.Second)
	app.WaitForGone("id:rearrange-pdf-pages", time.Second)
	app.Press("id:organize-pdf-pages")
	app.WaitFor("role:button Remove from favorites", 5*time.Second)
	if got, _ := app.Storage().GetItem(favoritesKey); got != `["organize-pdf-pages","merge-pdf"]` {
		t.Fatalf("saved favorites = %s", got)
	}
}

func TestConvertedOutputPreview(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "two-pages.pdf")
	writeTwoPagePDF(t, input)

	for _, tc := range []struct {
		tool, suffix string
	}{
		{"pdf-to-tiff", ".zip"},
		{"pdf-to-html", ".html"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			app := nsgotest.Start(t, Root, nsgotest.Size(1280, 820), nsgotest.ManualFrames(), nsgotest.Storage(map[string]string{languageKey: english}))
			app.PickFiles = func(nsgotest.FilePick) []core.File {
				return []core.File{{Name: "two-pages.pdf", Path: input}}
			}
			exported := filepath.Join(dir, tc.tool+tc.suffix)
			app.SaveFile = func(nsgotest.FileSave) string { return exported }

			app.Press("id:" + tc.tool)
			app.Press("id:pick-pdf")
			app.WaitFor("id:document-preview", 15*time.Second)
			app.Press("id:generate-result")
			app.WaitFor("text:Result preview", 15*time.Second)
			app.WaitFor("id:document-preview", 15*time.Second)
			app.Press("id:preview-next-page")
			app.WaitFor("text:2 / 2", 5*time.Second)
			app.WaitFor("id:document-preview", 15*time.Second)

			app.Press("id:back-to-input")
			app.Press("id:show-result-preview")
			app.WaitFor("text:2 / 2", 5*time.Second)
			app.Press("id:save-result")
			app.WaitFor("text:File exported.", 5*time.Second)
			if tc.suffix == ".zip" {
				archive, err := zip.OpenReader(exported)
				if err != nil {
					t.Fatal(err)
				}
				defer archive.Close()
				if len(archive.File) != 2 || archive.File[1].Name != "page-002.tiff" {
					t.Fatalf("unexpected TIFF archive entries: %v", archive.File)
				}
			}
		})
	}
}

func writeTwoPagePDF(t *testing.T, path string) {
	t.Helper()
	var inputs []io.ReadSeeker
	for _, name := range []string{"A.pdf", "B.pdf"} {
		src, err := os.Open(filepath.Join("..", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		defer src.Close()
		inputs = append(inputs, src)
	}
	dst, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	runErr := document.Merge(t.Context(), inputs, dst)
	closeErr := dst.Close()
	if runErr != nil {
		t.Fatal(runErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}
