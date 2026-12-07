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
					e.editButton(locales.RetryPreview, p.restart),
				}}
		}
		if p.output != nil {
			return emptyWorkspace(cx, locales.PreviewLoading)
		}
		return emptyWorkspace(cx, locales.ReadingPDF)
	})
}

func (e *editor) documentPreview(cx *core.Scope, p *previewSession) core.Node {
	page := e.current.Get
	position := func() int { return slices.Index(e.order.Get(), e.current.Get()) }
	total := func() int { return len(e.order.Get()) }
	step := func(delta int) {
		order := e.order.GetUntracked()
		index := slices.Index(order, e.current.GetUntracked()) + delta
		if index >= 0 && index < len(order) {
			e.current.Set(order[index])
		}
	}
	if p.output != nil {
		page = p.page.Get
		position = func() int { return p.page.Get() - 1 }
		total = p.pageCount.Get
		step = func(delta int) {
			p.page.Set(min(p.pageCount.GetUntracked(), max(1, p.page.GetUntracked()+delta)))
		}
	}
	size := core.NewSignal(cx, core.Size{})
	target := core.NewMemo(cx, func() previewRequest {
		box := size.Get()
		if box.Width <= 0 || box.Height <= 0 {
			return previewRequest{}
		}
		return previewRequest{page: page(), side: previewSide(box)}
	})
	frame := core.NewMemo(cx, func() renderedPage { return p.frame(target.Get()) })
	type frameState struct {
		page      int
		pointSize core.Size
		hasImage  bool
		failed    bool
	}
	state := core.NewMemo(cx, func() frameState {
		detail := frame.Get()
		return frameState{target.Get().page, detail.pointSize, detail.image != nil, detail.failed}
	})
	cx.Effect(func() {
		req := target.Get()
		resultPageChanged := p.output != nil && req.page != p.focus.page
		p.setFocus(req)
		if req.page > 0 {
			if resultPageChanged {
				p.requestDetail(req)
			} else {
				cx.AfterFunc(detailDelay, func() { p.requestDetail(req) })
			}
		}
	})
	cx.Cleanup(func() { p.setFocus(previewRequest{}) })

	prev := ui.IconButton{Icon: lucide.ChevronLeft, Size: 40, IconSize: 18, TestID: "preview-previous-page",
		LabelFunc: func() string { return locales.PreviousPage(cx) },
		Disabled:  func() bool { return position() <= 0 }, OnPress: func() { step(-1) }}
	next := ui.IconButton{Icon: lucide.ChevronRight, Size: 40, IconSize: 18, TestID: "preview-next-page",
		LabelFunc: func() string { return locales.NextPage(cx) },
		Disabled:  func() bool { return position() >= total()-1 }, OnPress: func() { step(1) }}

	return core.View{Style: fill, Children: []core.Node{
		core.View{TestID: "preview-canvas", Class: "bg-slate-200 dark:bg-slate-950",
			Style:    fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden}),
			OnLayout: func(bounds core.Bounds) { size.Set(bounds.Size) },
			Children: []core.Node{core.Dynamic(func(view *core.Scope) core.Node {
				current := state.Get()
				if current.failed {
					return core.View{Style: core.Style{Gap: 8, AlignItems: core.AlignCenter}, Children: []core.Node{
						core.Text{Class: mutedClass, Role: core.RoleStatus, ContentFunc: func() string { return locales.PreviewUnavailable(cx) }},
						e.editButton(locales.RetryPreview, func() { p.retryDetail(target.GetUntracked()) }),
					}}
				}
				if !current.hasImage {
					return core.Text{Class: mutedClass, Role: core.RoleStatus, ContentFunc: func() string { return locales.PreviewLoading(cx) }}
				}
				initial := *frame.GetUntracked().image
				var placeholder core.ImageSource
				if thumb := p.thumbnails[current.page].image; thumb != nil {
					placeholder = *thumb
				}
				source := func() core.ImageSource {
					if image := frame.Get().image; image != nil {
						return *image
					}
					return initial
				}
				// Keep page controls and active gestures mounted when the thumbnail
				// is replaced by a sharper image of the same page.
				picture := core.Image{
					TestID: "document-preview", SourceFunc: source, Placeholder: placeholder, ResizeMode: core.Contain,
					LabelFunc: func() string { return locales.Page(cx, page()) },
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
						pixels := source().Size
						scale := min(w/pixels.Width, h/pixels.Height)
						return core.Style{Width: core.Pt(pixels.Width * scale), Height: core.Pt(pixels.Height * scale),
							FlexShrink: core.NoShrink, Transform: core.Transform{Rotate: float32(angle)},
							ShadowColor: core.RGBA(0x0f172a, 0.24), ShadowRadius: 5, ShadowOffset: core.Point{Y: 3}}
					},
				}
				if e.tool == request.CropPDF && current.pointSize.Width > 0 && current.pointSize.Height > 0 {
					return e.cropFrame(picture, current.pointSize)
				}
				switch e.tool {
				case request.HalvePDF:
					return e.halvePreview(picture)
				case request.AnnotatePDF, request.RedactPDF, request.PDFToExcel:
					return e.regionPreview(view, picture)
				}
				return picture
			})}},
		core.View{Class: surfaceClass + " border-t " + dividerClass,
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 8, Padding: core.All(6)},
			Children: []core.Node{
				prev,
				core.Text{TestID: "preview-position", Role: core.RoleStatus, ContentFunc: func() string {
					return locales.PreviewPosition(cx, position()+1, total())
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

func (e *editor) cropFrame(picture core.Image, page core.Size) core.Node {
	originalStyle := picture.StyleFunc
	picture.StyleFunc = func() core.Style { return core.Style{Width: core.Pct(100), Height: core.Pct(100)} }
	const mmToPoints = 72.0 / 25.4
	fractions := func() (top, right, bottom, left core.Points) {
		m := e.options.Get().crop
		return core.Points(100*m.Top*mmToPoints) / page.Height, core.Points(100*m.Right*mmToPoints) / page.Width,
			core.Points(100*m.Bottom*mmToPoints) / page.Height, core.Points(100*m.Left*mmToPoints) / page.Width
	}
	invalid := func() bool {
		t, r, b, l := fractions()
		return t+b >= 100 || l+r >= 100
	}
	return core.View{StyleFunc: func() core.Style {
		return originalStyle().Merge(core.Style{Position: core.Relative})
	}, Children: []core.Node{
		picture,
		core.Show{When: func() bool { return len(e.selected.Get()) == 0 || e.selected.Get()[e.current.Get()] }, Then: func(_ *core.Scope) core.Node {
			return core.Show{When: invalid, Then: func(_ *core.Scope) core.Node {
				return core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(4), Left: core.Pt(4), Right: core.Pt(4)},
					Class: "bg-white dark:bg-slate-900", Children: []core.Node{
						core.Text{Role: core.RoleStatus, ContentFunc: func() string { return locales.CropOutside(e.cx) }},
					}}
			}, Else: func(_ *core.Scope) core.Node {
				return core.View{TestID: "crop-boundary", Class: "border-2 border-blue-600", StyleFunc: func() core.Style {
					t, r, b, l := fractions()
					return core.Style{Position: core.Absolute, Top: core.Pct(float32(t)), Right: core.Pct(float32(r)), Bottom: core.Pct(float32(b)), Left: core.Pct(float32(l))}
				}}
			}}
		}},
	}}
}
