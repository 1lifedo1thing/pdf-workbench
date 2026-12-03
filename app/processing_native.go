//go:build !js

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document"
	"pdfworkbench/internal/document/request"
	"pdfworkbench/internal/preview"
)

func release(files []core.File) {
	for _, file := range files {
		if file.Temporary && file.Path != "" {
			os.Remove(file.Path)
		}
	}
}

func prepareOffline(_ *core.Scope, _ func(message)) {
	if runtime.GOOS == "android" {
		preview.WarmUp()
	}
}

func webCacheSettings(_ *core.Scope, _ func() bool) (core.Node, core.Node) { return nil, nil }

func generate(ctx, lifetime context.Context, cache string, files []core.File, task request.Task) (*output, error) {
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		open := func() (io.ReadSeekCloser, error) {
			src, err := os.Open(file.Path)
			if err != nil {
				return nil, fileError(locales.OpenFailed, file.Name, err)
			}
			return src, nil
		}
		if _, imageImport := task.Tool.ImageImportKind(); imageImport {
			task.ImageInputs = append(task.ImageInputs, open)
			continue
		}
		src, err := open()
		if err != nil {
			return nil, err
		}
		defer src.Close()
		task.Inputs = append(task.Inputs, src)
	}
	if task.Tool.Analysis() {
		var dst bytes.Buffer
		_, err := document.Generate(ctx, task, &dst, nil, nil)
		if err != nil {
			return nil, err
		}
		return &output{save: core.SaveOptions{Data: dst.Bytes()}}, nil
	}

	if cache != "" {
		if err := os.MkdirAll(cache, 0700); err != nil {
			return nil, localizedError{locales.PrepareOutputFailed, err}
		}
	}
	format := task.Tool.Format()
	dst, err := os.CreateTemp(cache, "pdfworkbench-*"+filepath.Ext(format.Name))
	if err != nil {
		return nil, localizedError{locales.PrepareOutputFailed, err}
	}
	path := dst.Name()
	result, runErr := document.Generate(ctx, task, dst, func() error {
		if err := dst.Truncate(0); err != nil {
			return err
		}
		_, err := dst.Seek(0, io.SeekStart)
		return err
	}, nil)
	closeErr := dst.Close()
	if runErr != nil {
		os.Remove(path)
		return nil, runErr
	}
	if closeErr != nil {
		os.Remove(path)
		return nil, localizedError{locales.SaveFailed, closeErr}
	}

	remove := func() { os.Remove(path) }
	stop := context.AfterFunc(lifetime, remove)
	out := &output{
		originalBytes: result.OriginalBytes, outputBytes: result.OutputBytes, originalUsed: result.OriginalUsed, partial: result.Partial,
		warnings: result.Warnings,
		save:     core.SaveOptions{Name: downloadName(result.Format.Name, result.OriginalUsed, files), MIME: result.Format.MIME, Path: path},
		cleanup: func() {
			stop()
			remove()
		},
	}
	return out, nil
}

type nativePreview struct {
	*preview.Document
	file *os.File
}

func renderResultImage(ctx context.Context, file core.File, side int) ([]byte, error) {
	src, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close()
	reader, ok := src.(io.ReadSeeker)
	if !ok {
		data, err := io.ReadAll(src)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	var dst bytes.Buffer
	_, err = document.Generate(ctx, request.Task{Tool: request.PreviewImage, PreviewSide: side, Inputs: []io.ReadSeeker{reader}}, &dst, nil, nil)
	return dst.Bytes(), err
}

func (p *nativePreview) Render(page, side int, geometry bool) ([]byte, core.Size, error) {
	var size core.Size
	if geometry {
		w, h, err := p.PageSize(page)
		if err != nil {
			return nil, size, err
		}
		size = core.Size{Width: core.Points(w), Height: core.Points(h)}
	}
	data, err := p.Document.Render(page, side)
	return data, size, err
}

func (p *nativePreview) Close() {
	p.Document.Close()
	p.file.Close()
}

func openPreview(ctx context.Context, file core.File) (previewSource, int, error) {
	src, err := os.Open(file.Path)
	if err != nil {
		return nil, 0, fileError(locales.OpenFailed, file.Name, err)
	}
	info, err := src.Stat()
	if err != nil {
		src.Close()
		return nil, 0, fileError(locales.ReadFailed, file.Name, err)
	}
	if err := ctx.Err(); err != nil {
		src.Close()
		return nil, 0, err
	}
	doc, err := preview.Open(ctx, src, info.Size())
	if err != nil {
		src.Close()
		return nil, 0, err
	}
	return &nativePreview{Document: doc, file: src}, doc.Pages, nil
}
