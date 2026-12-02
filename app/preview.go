package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"slices"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
)

const thumbnailLimit = 48

type previewSource interface {
	Render(page int) ([]byte, error)
	Close()
}

type stoppedPreviewError struct{ error }

func (e stoppedPreviewError) Unwrap() error { return e.error }

type thumbnail struct {
	image   *image.RGBA
	failed  bool
	stopped bool
}

type previewSession struct {
	editor   *editor
	file     core.File
	stop     context.CancelFunc
	requests chan int
	ready    *core.Signal[bool]
	failure  *core.Signal[message]
	revision *core.Signal[int]
	visible  []int
	pending  int
	cache    map[int]thumbnail
	age      []int
}

func newPreviewSession(e *editor, file core.File) *previewSession {
	ctx, stop := context.WithCancel(e.lifetime)
	p := &previewSession{
		editor: e, file: file, stop: stop, requests: make(chan int, 1),
		ready: core.NewSignal(e.cx, false), failure: core.NewSignalFunc[message](e.cx, nil, nil),
		revision: core.NewSignal(e.cx, 0), cache: make(map[int]thumbnail),
	}
	go p.run(ctx)
	return p
}

func (p *previewSession) run(ctx context.Context) {
	source, count, err := openPreview(ctx, p.file)
	if err != nil {
		p.post(ctx, func() { p.failure.Set(failureMessage(err)) })
		return
	}
	defer source.Close()
	p.post(ctx, func() {
		if len(p.editor.order.GetUntracked()) != count {
			order := make([]int, count)
			for i := range order {
				order[i] = i + 1
			}
			p.editor.order.Set(order)
			p.editor.selected.Set(map[int]bool{})
			p.editor.clearResult()
		}
		p.ready.Set(true)
	})

	for {
		select {
		case <-ctx.Done():
			return
		case page := <-p.requests:
			if ctx.Err() != nil {
				return
			}
			data, err := source.Render(page)
			var stopped stoppedPreviewError
			result := thumbnail{failed: err != nil, stopped: errors.As(err, &stopped)}
			if err == nil {
				img, err := jpeg.Decode(bytes.NewReader(data))
				result.failed = err != nil
				if err == nil {
					result.image = image.NewRGBA(img.Bounds())
					draw.Draw(result.image, img.Bounds(), img, img.Bounds().Min, draw.Src)
				}
			}
			p.post(ctx, func() {
				p.pending = 0
				p.store(page, result)
				p.next()
			})
		}
	}
}

func (p *previewSession) post(ctx context.Context, fn func()) {
	if ctx.Err() == nil {
		p.editor.cx.Post(func() {
			if p.editor.preview.GetUntracked() == p && ctx.Err() == nil {
				fn()
			}
		})
	}
}

func (p *previewSession) setVisible(indices, order []int) {
	if p.editor.preview.GetUntracked() != p {
		return
	}
	p.visible = p.visible[:0]
	for _, index := range indices {
		if index >= 0 && index < len(order) {
			p.visible = append(p.visible, order[index])
		}
	}
	p.next()
}

func (p *previewSession) next() {
	if p.pending != 0 {
		return
	}
	for _, page := range p.visible {
		if _, cached := p.cache[page]; !cached {
			p.request(page)
			return
		}
	}
}

func (p *previewSession) request(page int) {
	p.pending = page
	p.requests <- page
}

func (p *previewSession) retry(page int) {
	if p.cache[page].stopped {
		p.editor.loadPreview(p.file)
		return
	}
	delete(p.cache, page)
	p.revision.Set(p.revision.GetUntracked() + 1)
	if p.pending == 0 {
		p.request(page)
	}
}

func (p *previewSession) store(page int, result thumbnail) {
	if len(p.cache) == thumbnailLimit {
		for _, old := range p.age {
			if !slices.Contains(p.visible, old) {
				delete(p.cache, old)
				break
			}
		}
		if len(p.cache) == thumbnailLimit {
			delete(p.cache, p.age[0])
		}
	}
	kept := p.age[:0]
	for _, old := range p.age {
		if _, cached := p.cache[old]; cached {
			kept = append(kept, old)
		}
	}
	p.age = append(kept, page)
	p.cache[page] = result
	p.revision.Set(p.revision.GetUntracked() + 1)
}

func (p *previewSession) thumbnail(page int) thumbnail {
	p.revision.Get()
	return p.cache[page]
}

func (e *editor) previewPanel(cx *core.Scope, p *previewSession) core.Node {
	return core.View{Style: core.Style{Gap: 8}, Children: []core.Node{
		heading(cx, locales.PagesHeading, 2),
		core.Dynamic(func(view *core.Scope) core.Node {
			if err := p.failure.Get(); err != nil {
				return core.View{Style: core.Style{Gap: 8, AlignItems: core.AlignStart}, Children: []core.Node{
					core.Text{Class: mutedClass, Role: core.RoleStatus, ContentFunc: func() string { return err(cx) }},
					e.editButton(locales.RetryPreview, func() { e.loadPreview(p.file) }),
				}}
			}
			if !p.ready.Get() {
				return core.Text{Class: mutedClass, Role: core.RoleStatus, ContentFunc: func() string { return locales.ReadingPDF(cx) }}
			}
			return e.pages(view, p)
		}),
	}}
}
