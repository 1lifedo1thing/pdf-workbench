package main

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/internal/document/request"
)

const (
	thumbnailSidePixels = 192
	thumbnailLimit      = 48
	detailLimit         = 4
	detailDelay         = 110 * time.Millisecond
)

type previewSource interface {
	Render(page, side int, geometry bool) ([]byte, core.Size, error)
	Close()
}

type stoppedPreviewError struct{ error }

func (e stoppedPreviewError) Unwrap() error { return e.error }

type previewRequest struct{ page, side int }

type renderedPage struct {
	pointSize core.Size
	image     *core.ImageSource
	failed    bool
	stopped   bool
}

type previewSession struct {
	editor       *editor
	file         core.File
	output       *output
	page         *core.Signal[int]
	pageCount    *core.Signal[int]
	stop         context.CancelFunc
	closed       chan struct{}
	requests     chan previewRequest
	ready        *core.Signal[bool]
	failure      *core.Signal[message]
	revision     *core.Signal[int]
	visible      []int
	pending      previewRequest
	focus        previewRequest
	detailWanted bool
	thumbnails   map[int]renderedPage
	thumbnailAge []int
	details      map[previewRequest]renderedPage
	detailAge    []previewRequest
}

func newPreviewSession(e *editor, file core.File, output *output, startPage int) *previewSession {
	ctx, stop := context.WithCancel(e.lifetime)
	p := &previewSession{
		editor: e, file: file, output: output, stop: stop, closed: make(chan struct{}), requests: make(chan previewRequest, 1),
		page: core.NewSignal(e.cx, 1), pageCount: core.NewSignal(e.cx, 0),
		ready: core.NewSignal(e.cx, false), failure: core.NewSignalFunc[message](e.cx, nil, nil),
		revision: core.NewSignal(e.cx, 0), thumbnails: make(map[int]renderedPage), details: make(map[previewRequest]renderedPage),
	}
	go p.run(ctx, startPage)
	return p
}

func (p *previewSession) run(ctx context.Context, startPage int) {
	defer close(p.closed)
	var source previewSource
	var count int
	var err error
	if p.output != nil {
		source, count, err = openResultPreview(ctx, p.editor, p.output)
	} else {
		source, count, err = openPreview(ctx, p.file)
	}
	if err != nil {
		p.post(ctx, func() { p.failure.Set(failureMessage(err)) })
		return
	}
	defer source.Close()
	p.post(ctx, func() {
		if p.output != nil {
			p.pageCount.Set(count)
			p.ready.Set(true)
			return
		}
		e := p.editor
		if len(e.order.GetUntracked()) != count {
			order := make([]int, count)
			for i := range order {
				order[i] = i + 1
			}
			e.order.Set(order)
			if e.tool != request.MergePDF {
				e.selected.Set(map[int]bool{})
				e.clearResult()
			}
		}
		e.current.Set(min(max(1, startPage), count))
		p.ready.Set(true)
	})

	for {
		select {
		case <-ctx.Done():
			return
		case req := <-p.requests:
			if ctx.Err() != nil {
				return
			}
			data, pointSize, err := source.Render(req.page, req.side, p.editor.tool == request.CropPDF)
			var stopped stoppedPreviewError
			result := renderedPage{pointSize: pointSize, failed: err != nil, stopped: errors.As(err, &stopped)}
			if err == nil {
				config, err := jpeg.DecodeConfig(bytes.NewReader(data))
				result.failed = err != nil
				if err == nil {
					// The platform decodes the JPEG. Passing packed bytes avoids copying
					// a full decoded frame through Go and the presentation backend.
					result.image = &core.ImageSource{Data: data, Size: core.Size{
						Width: core.Points(config.Width), Height: core.Points(config.Height),
					}}
				}
			}
			p.post(ctx, func() {
				p.pending = previewRequest{}
				p.store(req, result)
				p.next()
			})
		}
	}
}

func (p *previewSession) post(ctx context.Context, fn func()) {
	if ctx.Err() == nil {
		p.editor.cx.Post(func() {
			if p.active() && ctx.Err() == nil {
				fn()
			}
		})
	}
}

func (p *previewSession) active() bool {
	if p.output != nil {
		return p.editor.resultPreview.GetUntracked() == p
	}
	return p.editor.preview.GetUntracked() == p
}

func (p *previewSession) restart() {
	if p.output != nil {
		p.editor.loadResultPreview(p.output)
	} else {
		p.editor.loadPreview(p.file, p.editor.current.GetUntracked())
	}
}

func (p *previewSession) setVisible(indices, order []int) {
	p.visible = p.visible[:0]
	for _, index := range indices[:min(len(indices), thumbnailLimit-1)] {
		if index >= 0 && index < len(order) {
			p.visible = append(p.visible, order[index])
		}
	}
	p.next()
}

func (p *previewSession) setFocus(req previewRequest) {
	p.focus = req
	p.detailWanted = false
	p.next()
}

func (p *previewSession) requestDetail(req previewRequest) {
	if p.focus == req {
		p.detailWanted = true
		p.next()
	}
}

func (p *previewSession) next() {
	if p.pending.page != 0 || !p.active() {
		return
	}
	if req := p.focus; req.page > 0 {
		if _, cached := p.thumbnails[req.page]; !cached && p.output == nil {
			p.request(previewRequest{req.page, thumbnailSidePixels})
			return
		}
		if _, cached := p.details[req]; p.detailWanted && !cached {
			p.request(req)
			return
		}
	}
	for _, page := range p.visible {
		if _, cached := p.thumbnails[page]; !cached {
			p.request(previewRequest{page, thumbnailSidePixels})
			return
		}
	}
}

func (p *previewSession) request(req previewRequest) {
	p.pending = req
	p.requests <- req
}

func (p *previewSession) retryDetail(req previewRequest) {
	if p.details[req].stopped || p.thumbnails[req.page].stopped {
		p.restart()
		return
	}
	delete(p.details, req)
	if p.thumbnails[req.page].failed {
		delete(p.thumbnails, req.page)
	}
	p.revision.Update(func(rev int) int { return rev + 1 })
	p.requestDetail(req)
}

func (p *previewSession) retry(page int) {
	if p.thumbnails[page].stopped {
		p.restart()
		return
	}
	delete(p.thumbnails, page)
	p.revision.Update(func(rev int) int { return rev + 1 })
	p.next()
}

func (p *previewSession) store(req previewRequest, result renderedPage) {
	if req.side == thumbnailSidePixels {
		p.thumbnailAge = append(without(p.thumbnailAge, req.page), req.page)
		p.thumbnails[req.page] = result
		if len(p.thumbnailAge) > thumbnailLimit {
			for i, old := range p.thumbnailAge {
				if old != p.focus.page && !slices.Contains(p.visible, old) {
					delete(p.thumbnails, old)
					p.thumbnailAge = slices.Delete(p.thumbnailAge, i, i+1)
					break
				}
			}
		}
	} else {
		p.detailAge = append(without(p.detailAge, req), req)
		p.details[req] = result
		if len(p.detailAge) > detailLimit {
			delete(p.details, p.detailAge[0])
			p.detailAge = p.detailAge[1:]
		}
	}
	p.revision.Update(func(rev int) int { return rev + 1 })
}

func without[T comparable](values []T, value T) []T {
	if i := slices.Index(values, value); i >= 0 {
		return slices.Delete(values, i, i+1)
	}
	return values
}

func (p *previewSession) thumbnail(page int) renderedPage {
	p.revision.Get()
	return p.thumbnails[page]
}

func (p *previewSession) frame(req previewRequest) renderedPage {
	p.revision.Get()
	detail := p.details[req]
	if detail.image != nil {
		return detail
	}
	if thumb := p.thumbnails[req.page]; thumb.image != nil {
		return thumb
	}
	return detail
}
