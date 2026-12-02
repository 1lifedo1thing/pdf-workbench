package main

import (
	"slices"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/request"
)

const thumbnailSide = 106

func (e *editor) pages(cx *core.Scope, p *previewSession) core.Node {
	list := &pageList{
		editor: e, preview: p, ref: &core.Ref{},
		rows: make(map[*core.Ref]func() int), target: core.NewSignal(cx, 0),
	}
	hint, controls := e.pageOptions()
	visible := core.NewSignalFunc[[]int](cx, nil, slices.Equal)
	cx.Effect(func() { p.setVisible(visible.Get(), e.order.Get()) })
	return core.View{Style: core.Style{Gap: 8}, Children: []core.Node{
		core.Text{Class: mutedClass, ContentFunc: func() string { return hint(cx) }},
		core.View{Style: actionRow, Children: controls},
		statusText(cx, e.pageStatus),
		core.List{
			Ref: list.ref, TestID: "page-list", EstimatedSize: 126, Gap: 8,
			Count: func() int { return len(e.order.Get()) },
			Row:   list.row,
			StyleFunc: func() core.Style {
				count := len(e.order.Get())
				available := min(core.Points(640), max(core.Points(274), cx.Env().Window().Height*0.54))
				height := min(core.Points(count)*136, available)
				return core.Style{Height: core.Pt(height), Width: core.Pct(100)}
			},
			OnViewableItemsChange: func(items core.ViewableItems) {
				indices := make([]int, 0, len(items.Viewable))
				for _, item := range items.Viewable {
					indices = append(indices, item.Index)
				}
				visible.Set(indices)
			},
		},
	}}
}

func (e *editor) pageOptions() (message, []core.Node) {
	cx := e.cx
	var hint message
	countText := func() string { return locales.PageCount(cx, len(e.order.Get())) }
	var options []core.Node
	switch e.tool {
	case request.SplitPDF:
		hint = locales.ChooseSplits
		countText = func() string { return locales.SplitParts(cx, len(e.selected.Get())+1) }
		all := button(cx, locales.SplitEveryPage, true, func() {
			next := make(map[int]bool)
			for page := 1; page < len(e.order.GetUntracked()); page++ {
				next[page] = true
			}
			e.setSelected(next)
		})
		all.Disabled = func() bool {
			return e.active.Get() != idle || len(e.selected.Get()) == len(e.order.Get())-1
		}
		clear := button(cx, locales.ClearSplits, true, func() { e.setSelected(map[int]bool{}) })
		clear.Disabled = func() bool { return e.active.Get() != idle || len(e.selected.Get()) == 0 }
		options = append(options, all, clear)
	case request.RotatePDF:
		hint = locales.ChooseRotate
		for _, angle := range []int{90, 180, 270} {
			options = append(options, choice(
				func() string { return strconv.Itoa(angle) + "°" },
				func() string { return locales.RotationLabel(cx, angle) },
				func() bool { return e.rotation.Get() == angle },
				func() bool { return e.active.Get() != idle },
				func() {
					if e.rotation.GetUntracked() != angle {
						e.clearResult()
						e.rotation.Set(angle)
					}
				},
			))
		}
	case request.ExtractPDF:
		hint = locales.ChoosePages
	case request.DeletePDF:
		hint = locales.ChooseDelete
	case request.ReorderPDF:
		hint = locales.ChooseReorder
	}
	if e.tool == request.RotatePDF || e.tool == request.ExtractPDF || e.tool == request.DeletePDF {
		countText = func() string { return locales.PageSelected(cx, len(e.selected.Get())) }
	}
	return hint, append(options, core.Text{Class: mutedClass, Role: core.RoleStatus, ContentFunc: countText})
}

func choice(text, label func() string, checked, disabled func() bool, press func()) core.Node {
	return core.View{
		Class: "rounded-lg border border-slate-300 hover:bg-slate-100 focus-visible:border-blue-700 dark:border-slate-600 dark:hover:bg-slate-800",
		ClassFunc: func() string {
			if checked() {
				return "bg-blue-100 border-blue-600 dark:bg-slate-700 dark:border-blue-300"
			}
			return ""
		},
		Style: core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, MinHeight: core.Pt(44),
			Padding: core.Edges{Left: 10, Right: 10, Top: 6, Bottom: 6}, Cursor: core.CursorPointer, FlexShrink: 1},
		Role: core.RoleCheckbox, LabelFunc: label, Checked: checked, Disabled: disabled,
		OnPress: func(core.PressEvent) { press() },
		Children: []core.Node{
			core.Text{ContentFunc: text, Style: core.Style{FontSize: 14, FontWeight: core.FontWeightMedium}, PointerEvents: core.PointerEventsNone},
		},
	}
}

type pageList struct {
	editor  *editor
	preview *previewSession
	ref     *core.Ref
	rows    map[*core.Ref]func() int
	target  *core.Signal[int]
}

func (l *pageList) row(cx *core.Scope, row core.ListRow) core.Node {
	e, p := l.editor, l.preview
	page := func() int {
		order := e.order.Get()
		if index := row.Index(); index >= 0 && index < len(order) {
			return order[index]
		}
		return 0
	}
	ref := &core.Ref{}
	if e.tool == request.ReorderPDF {
		l.rows[ref] = page
		cx.Cleanup(func() { delete(l.rows, ref) })
	}
	thumb := core.NewMemo(cx, func() thumbnail { return p.thumbnail(page()) })
	pageLabel := func() string { return locales.Page(cx, page()) }
	retry := button(cx, locales.RetryPreview, true, func() { p.retry(page()) })
	retry.LabelFunc = func() string { return locales.RetryPage(cx, page()) }
	retry.Disabled = func() bool { return e.active.Get() != idle }
	controls := []core.Node{
		core.Text{ContentFunc: pageLabel, Style: core.Style{FontWeight: core.FontWeightBold}},
		core.Show{When: func() bool { return thumb.Get().failed }, Then: func(_ *core.Scope) core.Node { return retry }},
	}
	switch e.tool {
	case request.ReorderPDF:
		moveUp := button(cx, locales.MoveUp, true, func() { e.movePage(page(), row.Index()-1) })
		moveUp.LabelFunc = func() string { return locales.MovePageUp(cx, page()) }
		moveUp.Disabled = func() bool { return e.active.Get() != idle || row.First() }
		moveDown := button(cx, locales.MoveDown, true, func() { e.movePage(page(), row.Index()+1) })
		moveDown.LabelFunc = func() string { return locales.MovePageDown(cx, page()) }
		moveDown.Disabled = func() bool { return e.active.Get() != idle || row.Last() }
		controls = append(controls, core.Show{
			When: func() bool { return row.Count() > 1 },
			Then: func(view *core.Scope) core.Node {
				return core.View{Style: actionRow, Children: []core.Node{l.dragHandle(view, page), moveUp, moveDown}}
			},
		})
	case request.SplitPDF:
		label := func() string {
			if e.selected.Get()[page()] {
				return locales.ClearSplitAfter(cx, page())
			}
			return locales.SplitAfter(cx, page())
		}
		controls = append(controls, core.Show{
			When: func() bool { return !row.Last() },
			Then: func(_ *core.Scope) core.Node {
				return choice(label, label, func() bool { return e.selected.Get()[page()] },
					func() bool { return e.active.Get() != idle }, func() { e.toggle(page()) })
			},
		})
	default:
		label := func() string {
			if e.selected.Get()[page()] {
				return locales.DeselectPage(cx, page())
			}
			return locales.SelectPage(cx, page())
		}
		controls = append(controls, choice(label, label, func() bool { return e.selected.Get()[page()] },
			func() bool { return e.active.Get() != idle }, func() { e.toggle(page()) }))
	}

	return core.View{
		Ref: ref, TestID: "page-row",
		Class: "rounded-xl border border-slate-200 bg-slate-50 dark:border-slate-700 dark:bg-slate-800",
		ClassFunc: func() string {
			if l.target.Get() != 0 && l.target.Get() == page() {
				return "border-blue-600 bg-blue-100 dark:border-blue-300 dark:bg-slate-700"
			}
			return ""
		},
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, Padding: core.All(8)},
		Children: []core.Node{
			core.View{Class: "rounded-lg bg-slate-200 dark:bg-slate-900",
				Style: core.Style{Width: core.Pt(thumbnailSide), Height: core.Pt(thumbnailSide),
					AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children: []core.Node{core.Dynamic(func(_ *core.Scope) core.Node {
					image := thumb.Get()
					if image.image != nil {
						return core.Image{
							TestID: "page-thumbnail", ElementsHidden: true, Source: core.ImageSource{Pixels: image.image}, ResizeMode: core.Contain,
							StyleFunc: func() core.Style {
								style := core.Style{Width: core.Pt(thumbnailSide - 8), Height: core.Pt(thumbnailSide - 8)}
								if e.tool == request.RotatePDF && e.selected.Get()[page()] {
									style.Transform = core.Transform{Rotate: float32(e.rotation.Get())}
								}
								return style
							},
						}
					}
					text := message(locales.PreviewLoading)
					if image.failed {
						text = locales.PreviewUnavailable
					}
					return core.Text{Class: mutedClass, ContentFunc: func() string { return text(cx) },
						Style: core.Style{FontSize: 12, TextAlign: core.TextAlignCenter, Width: core.Pct(90)}}
				})}},
			core.View{Style: core.Style{Gap: 6, FlexGrow: 1, FlexShrink: 1, AlignItems: core.AlignStart}, Children: controls},
		},
	}
}

func (l *pageList) dragHandle(cx *core.Scope, page func() int) core.Node {
	var touchStart time.Time
	mouseDown := false
	source := 0
	return core.View{
		TestID: "drag-handle", LabelFunc: func() string { return locales.DragPage(cx, page()) },
		Style: core.Style{Cursor: core.CursorGrab, Width: core.Pt(44), MinHeight: core.Pt(44), Gap: 3,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
		Disabled: func() bool { return l.editor.active.Get() != idle },
		OnMouseDown: func(event core.MouseButtonEvent) {
			if event.Button == core.MouseButtonLeft {
				mouseDown = true
			}
		},
		OnMouseUp: func(event core.MouseButtonEvent) {
			if event.Button == core.MouseButtonLeft {
				mouseDown = false
			}
		},
		OnTouch: func(event core.TouchEvent) {
			switch event.Phase {
			case core.TouchStart:
				touchStart = time.Now()
			case core.TouchEnd, core.TouchCancel:
				touchStart = time.Time{}
			}
		},
		OnPan: func(event core.PanEvent) {
			switch event.Phase {
			case core.GestureBegan:
				held := !touchStart.IsZero() && time.Since(touchStart) >= 400*time.Millisecond
				if l.editor.active.GetUntracked() == idle && (mouseDown || held) {
					source = page()
				}
			case core.GestureEnded:
				if source != 0 && l.editor.active.GetUntracked() == idle {
					destination := l.pageAt(event.PagePosition)
					l.editor.movePage(source, slices.Index(l.editor.order.GetUntracked(), destination))
				}
				source, mouseDown = 0, false
			case core.GestureCancelled:
				source, mouseDown = 0, false
			}
			if source != 0 {
				l.target.Set(l.pageAt(event.PagePosition))
			} else {
				l.target.Set(0)
			}
		},
		Children: []core.Node{handleBar, handleBar, handleBar},
	}
}

var handleBar = core.View{
	Class: "rounded bg-blue-700 dark:bg-blue-300",
	Style: core.Style{Width: core.Pt(16), Height: core.Pt(2), PointerEvents: core.PointerEventsNone},
}

func (l *pageList) pageAt(at core.Point) int {
	if bounds, ok := l.ref.Bounds(); !ok || !inside(bounds, at) {
		return 0
	}
	for ref, page := range l.rows {
		if bounds, ok := ref.Bounds(); ok && inside(bounds, at) {
			return page()
		}
	}
	return 0
}

func inside(box core.Bounds, at core.Point) bool {
	return at.X >= box.Origin.X && at.X < box.Origin.X+box.Size.Width &&
		at.Y >= box.Origin.Y && at.Y < box.Origin.Y+box.Size.Height
}
