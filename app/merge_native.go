//go:build !js

package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/internal/document"
)

func release(files []core.File) {
	for _, file := range files {
		if file.Temporary && file.Path != "" {
			os.Remove(file.Path)
		}
	}
}

func prepareOffline(_ *core.Scope, _ func(string)) {}

func merge(ctx, lifetime context.Context, cache string, files []core.File) (*output, error) {
	inputs := make([]io.ReadSeeker, 0, len(files))
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		src, err := os.Open(file.Path)
		if err != nil {
			return nil, fmt.Errorf("无法打开 %s：%w", file.Name, err)
		}
		defer src.Close()
		inputs = append(inputs, src)
	}

	if cache != "" {
		if err := os.MkdirAll(cache, 0700); err != nil {
			return nil, fmt.Errorf("无法创建应用缓存：%w", err)
		}
	}
	dst, err := os.CreateTemp(cache, "pdfworkbench-*.pdf")
	if err != nil {
		return nil, fmt.Errorf("无法创建合并文件：%w", err)
	}
	path := dst.Name()
	mergeErr := document.Merge(ctx, inputs, dst)
	closeErr := dst.Close()
	if mergeErr != nil {
		os.Remove(path)
		return nil, fmt.Errorf("%s", document.UserMessage(mergeErr))
	}
	if closeErr != nil {
		os.Remove(path)
		return nil, fmt.Errorf("无法保存合并文件：%w", closeErr)
	}

	remove := func() { os.Remove(path) }
	stop := context.AfterFunc(lifetime, remove)
	out := &output{
		save: core.SaveOptions{Name: "merged.pdf", MIME: "application/pdf", Path: path},
		cleanup: func() {
			stop()
			remove()
		},
	}
	return out, nil
}
