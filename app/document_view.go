package main

import (
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/request"
)

func (e *editor) documentPane() core.Node {
	cx := e.cx
	return core.Dynamic(func(scope *core.Scope) core.Node {
		p := e.preview.Get()
		if p == nil {
			if e.tool == request.MergePDF {
				return emptyWorkspace(cx, locales.ChooseMergePreview)
			}
			return emptyWorkspace(cx, locales.OneFile)
		}
		if !p.ready.Get() {
			return e.previewStatus(p)
		}
		preview := e.documentPreview(scope, p)
		if e.tool != request.MergePDF {
			return preview
		}
		name := filename(p.file.Name)
		name.MaxLines = 1
		return core.View{Style: fill, Children: []core.Node{
			core.View{Class: surfaceClass + " border-b " + dividerClass,
				Style: core.Style{Padding: core.Symmetric(6, 12)}, Children: []core.Node{name}},
			preview,
		}}
	})
}

func (e *editor) previewStatus(p *previewSession) core.Node {
	cx := e.cx
	return core.Dynamic(func(_ *core.Scope) core.Node {
		if err := p.failure.Get(); err != nil {
			return core.View{Style: fill.Merge(core.Style{Gap: 8, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(10)}),
				Children: []core.Node{
					core.Text{Class: mutedClass, Role: core.RoleStatus, ContentFunc: func() string { return err(cx) },
						Style: core.Style{TextAlign: core.TextAlignCenter}},
					e.editButton(locales.RetryPreview, func() { e.loadPreview(p.file) }),
				}}
		}
		return emptyWorkspace(cx, locales.ReadingPDF)
	})
}

func (e *editor) documentPreview(cx *core.Scope, p *previewSession) core.Node {
	size := core.NewSignal(cx, core.Size{})
	target := core.NewMemo(cx, func() previewRequest {
		box := size.Get()
		if box.Width <= 0 || box.Height <= 0 {
			return previewRequest{}
		}
		return previewRequest{page: e.current.Get(), side: previewSide(box)}
	})
	frame := core.NewMemo(cx, func() renderedPage { return p.frame(target.Get()) })
	cx.Effect(func() {
		req := target.Get()
		p.setFocus(req)
		if req.page > 0 {
			cx.AfterFunc(detailDelay, func() { p.requestDetail(req) })
		}
	})
	cx.Cleanup(func() { p.setFocus(previewRequest{}) })

	position := func() int { return slices.Index(e.order.Get(), e.current.Get()) }
	step := func(delta int) {
		order := e.order.GetUntracked()
		index := slices.Index(order, e.current.GetUntracked()) + delta
		if index >= 0 && index < len(order) {
			e.current.Set(order[index])
		}
	}
	prev := ui.IconButton{Icon: lucide.ChevronLeft, Size: 40, IconSize: 18,
		LabelFunc: func() string { return locales.PreviousPage(cx) },
		Disabled:  func() bool { return position() <= 0 }, OnPress: func() { step(-1) }}
	next := ui.IconButton{Icon: lucide.ChevronRight, Size: 40, IconSize: 18,
		LabelFunc: func() string { return locales.NextPage(cx) },
		Disabled:  func() bool { return position() >= len(e.order.Get())-1 }, OnPress: func() { step(1) }}

	return core.View{Style: fill, Children: []core.Node{
		core.View{TestID: "preview-canvas", Class: "bg-slate-200 dark:bg-slate-950",
			Style:    fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden}),
			OnLayout: func(bounds core.Bounds) { size.Set(bounds.Size) },
			Children: []core.Node{core.Dynamic(func(_ *core.Scope) core.Node {
				detail := frame.Get()
				if detail.failed {
					return core.View{Style: core.Style{Gap: 8, AlignItems: core.AlignCenter}, Children: []core.Node{
						core.Text{Class: mutedClass, Role: core.RoleStatus, ContentFunc: func() string { return locales.PreviewUnavailable(cx) }},
						e.editButton(locales.RetryPreview, func() { p.retryDetail(target.GetUntracked()) }),
					}}
				}
				if detail.image == nil {
					return core.Text{Class: mutedClass, Role: core.RoleStatus, ContentFunc: func() string { return locales.PreviewLoading(cx) }}
				}
				var placeholder core.ImageSource
				if thumb := core.Untracked(cx, func() renderedPage { return p.thumbnail(target.GetUntracked().page) }); thumb.image != nil && thumb.image != detail.image {
					placeholder = *thumb.image
				}
				return core.Image{
					TestID: "document-preview", Source: *detail.image, Placeholder: placeholder, ResizeMode: core.Contain,
					LabelFunc: func() string { return locales.Page(cx, e.current.Get()) },
					StyleFunc: func() core.Style {
						angle := 0
						if e.tool == request.RotatePDF && e.selected.Get()[e.current.Get()] {
							angle = e.rotation.Get()
						}
						box := size.Get()
						w, h := max(1, box.Width-24), max(1, box.Height-24)
						if angle == 90 || angle == 270 {
							w, h = h, w
						}
						pixels := detail.image.Size
						scale := min(w/pixels.Width, h/pixels.Height)
						return core.Style{Width: core.Pt(pixels.Width * scale), Height: core.Pt(pixels.Height * scale),
							FlexShrink: 0, Transform: core.Transform{Rotate: float32(angle)},
							ShadowColor: core.RGBA(0x0f172a, 0.24), ShadowRadius: 5, ShadowOffset: core.Point{Y: 3}}
					},
				}
			})}},
		core.View{Class: surfaceClass + " border-t " + dividerClass,
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 8, Padding: core.All(6)},
			Children: []core.Node{
				prev,
				core.Text{TestID: "preview-position", Role: core.RoleStatus, ContentFunc: func() string {
					return locales.PreviewPosition(cx, position()+1, len(e.order.Get()))
				}, Style: core.Style{FontSize: 13, TextAlign: core.TextAlignCenter}},
				next,
			}},
	}}
}

func previewSide(box core.Size) int {
	switch side := max(box.Width, box.Height); {
	case side <= 480:
		return 480
	case side <= 720:
		return 720
	case side <= 1024:
		return 1024
	default:
		return 1280
	}
}
