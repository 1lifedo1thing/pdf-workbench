//go:build !js

package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/pdfcpu/pdfcpu/pkg/api"
)

func TestLocalMergeUI(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Storage(map[string]string{languageKey: chinese}))
	app.PickFiles = func(nsgotest.FilePick) []core.File {
		return []core.File{{Name: "A.pdf", Path: "../testdata/A.pdf"}, {Name: "B.pdf", Path: "../testdata/B.pdf"}}
	}
	out := filepath.Join(t.TempDir(), "saved.pdf")
	app.SaveFile = func(nsgotest.FileSave) string { return out }
	app.Press("role:button 添加 PDF")
	app.Press("role:button 上移")
	app.Press("role:button English")
	app.WaitFor("text:Files merge in list order. Use Move up to reorder them.", 5*time.Second)
	app.Press("role:button Merge PDFs")
	app.WaitFor("role:button Save PDF", 10*time.Second)
	app.Press("role:button 简体中文")
	app.WaitFor("text:合并完成，可以保存文件。", 5*time.Second)
	app.Press("role:button 保存 PDF")
	app.WaitFor("text:文件已导出。", 5*time.Second)
	dims, err := api.PageDimsFile(context.Background(), out)
	if err != nil || len(dims) != 2 || dims[0].Width != 400 || dims[1].Width != 300 {
		t.Fatalf("page order %v: %v", dims, err)
	}
}
