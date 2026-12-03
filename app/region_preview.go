package main

import (
	"slices"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/request"
)

func (e *editor) regionPreview(cx *core.Scope, picture core.Image) core.Node {
	baseStyle := picture.StyleFunc
	picture.StyleFunc = func() core.Style {
		return core.Style{Width: core.Pct(100), Height: core.Pct(100), PointerEvents: core.PointerEventsNone}
	}
	page := e.current.GetUntracked()
	ref := &core.Ref{}
	draft := core.NewSignal(cx, request.Region{})
	regionAt := func(event core.PanEvent) request.Region {
		b, ok := ref.Bounds()
		if !ok || b.Size.Width <= 0 || b.Size.Height <= 0 {
			return request.Region{}
		}
		x := float64(event.Position.X / b.Size.Width)
		y := float64(event.Position.Y / b.Size.Height)
		startX := float64((event.Position.X - event.Translation.X) / b.Size.Width)
		startY := float64((event.Position.Y - event.Translation.Y) / b.Size.Height)
		x, y = min(max(0, x), 1), min(max(0, y), 1)
		startX, startY = min(max(0, startX), 1), min(max(0, startY), 1)
		o := e.options.GetUntracked()
		if e.tool == request.PDFToExcel {
			o.regionKind, o.note = "", ""
		}
		return request.Region{Page: page, X: min(x, startX), Y: min(y, startY),
			Width: max(x, startX) - min(x, startX), Height: max(y, startY) - min(y, startY),
			Kind: o.regionKind, Text: o.note}
	}
	readOnly := e.tool == request.PDFToExcel && e.showResult.GetUntracked()
	view := core.View{
		Ref: ref, TestID: "region-preview", LabelFunc: func() string { return locales.DrawRegion(cx) },
		StyleFunc: func() core.Style {
			style := core.Style{Position: core.Relative}
			if !readOnly {
				style.Cursor = core.CursorCrosshair
			}
			return baseStyle().Merge(style)
		},
		OnPan: func(event core.PanEvent) {
			if e.active.GetUntracked() != idle || event.Phase == core.GestureCancelled {
				draft.Set(request.Region{})
				return
			}
			r := regionAt(event)
			if event.Phase == core.GestureEnded {
				draft.Set(request.Region{})
				if r.Width >= 0.003 && r.Height >= 0.003 {
					existing := e.regions.GetUntracked()
					e.clearResult()
					e.regions.Set(append(slices.Clone(existing), r))
				}
				return
			}
			draft.Set(r)
		},
		Children: []core.Node{
			picture,
			core.Dynamic(func(*core.Scope) core.Node {
				var nodes []core.Node
				for _, r := range e.regions.Get() {
					if r.Page == page {
						nodes = append(nodes, regionOverlay(r, e.tool == request.RedactPDF))
					}
				}
				if review := e.tables.Get(); review != nil {
					if len(review.detection.Tables) > 0 {
						r := review.detection.Tables[review.table.Get()].Region
						if r.Page == page {
							r.Kind = "highlight"
							nodes = append(nodes, regionOverlay(r, false))
						}
					}
					for _, r := range review.detection.Missed {
						if r.Page == page && (r.Width < 1 || r.Height < 1) {
							r.Kind = "highlight"
							nodes = append(nodes, regionOverlay(r, false))
						}
					}
				}
				if r := draft.Get(); r.Width > 0 && r.Height > 0 {
					nodes = append(nodes, regionOverlay(r, e.tool == request.RedactPDF))
				}
				return core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Bottom: core.Pt(0), Right: core.Pt(0), Left: core.Pt(0), PointerEvents: core.PointerEventsNone}, Children: nodes}
			}),
		},
	}
	if readOnly {
		view.OnPan = nil
		view.LabelFunc = func() string { return locales.Page(cx, page) }
	}
	return view
}

func regionOverlay(r request.Region, redact bool) core.Node {
	class := "border-2 border-blue-600"
	if redact {
		class = "bg-black"
	} else if r.Kind == "highlight" || r.Kind == "note" {
		class = "bg-yellow-400/40 border border-yellow-500"
	}
	return core.View{Class: class, Style: core.Style{
		Position: core.Absolute, PointerEvents: core.PointerEventsNone,
		Top: core.Pct(float32(100 * r.Y)), Left: core.Pct(float32(100 * r.X)),
		Width: core.Pct(float32(100 * r.Width)), Height: core.Pct(float32(100 * r.Height)),
	}}
}

func (e *editor) halvePreview(picture core.Image) core.Node {
	baseStyle := picture.StyleFunc
	picture.StyleFunc = func() core.Style { return core.Style{Width: core.Pct(100), Height: core.Pct(100)} }
	return core.View{StyleFunc: func() core.Style { return baseStyle().Merge(core.Style{Position: core.Relative}) }, Children: []core.Node{
		picture,
		core.Show{When: func() bool { return len(e.selected.Get()) == 0 || e.selected.Get()[e.current.Get()] }, Then: func(*core.Scope) core.Node {
			return core.View{Class: "bg-blue-600", StyleFunc: func() core.Style {
				style := core.Style{Position: core.Absolute, PointerEvents: core.PointerEventsNone}
				if e.options.Get().layout.Vertical {
					style.Left, style.Right, style.Top, style.Height = core.Pt(0), core.Pt(0), core.Pct(50), core.Pt(2)
				} else {
					style.Top, style.Bottom, style.Left, style.Width = core.Pt(0), core.Pt(0), core.Pct(50), core.Pt(2)
				}
				return style
			}}
		}},
	}}
}
