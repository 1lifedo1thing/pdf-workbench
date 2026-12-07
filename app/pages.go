package main

import (
	"slices"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/request"
)

const thumbnailSide = 78

func (e *editor) pages(cx *core.Scope, p *previewSession, openPreview func()) core.Node {
	list := &pageList{
		editor: e, preview: p, ref: &core.Ref{}, openPreview: openPreview,
		rows: make(map[*core.Ref]func() int), target: core.NewSignal(cx, 0),
	}
	visible := core.NewSignalFunc[[]int](cx, nil, slices.Equal)
	cx.Effect(func() { p.setVisible(visible.Get(), e.order.Get()) })
	cx.Cleanup(func() { p.setVisible(nil, nil) })
	return core.List{
		Ref: list.ref, TestID: "page-list", EstimatedSize: 102, Gap: 5,
		Count: func() int { return len(e.order.Get()) },
		Row:   list.row,
		Style: fill,
		OnViewableItemsChange: func(items core.ViewableItems) {
			indices := make([]int, 0, len(items.Viewable))
			for _, item := range items.Viewable {
				indices = append(indices, item.Index)
			}
			visible.Set(indices)
		},
	}
}

func (e *editor) pageOptions(compact bool) (message, []core.Node) {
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
		if compact {
			all.TextFunc = func() string { return locales.SplitEveryShort(cx) }
			all.LabelFunc = func() string { return locales.SplitEveryPage(cx) }
			all.Style.MinHeight = core.Pt(44)
			clear.TextFunc = func() string { return locales.ClearSplitsShort(cx) }
			clear.LabelFunc = func() string { return locales.ClearSplits(cx) }
			clear.Style.MinHeight = core.Pt(44)
		}
		options = append(options, all, clear)
	case request.RotatePDF:
		hint = locales.ChooseRotate
		options = append(options, ui.Tabs[int]{
			LabelFunc: func() string { return locales.ChooseRotate(cx) },
			OptionsFunc: func() []ui.Option[int] {
				var angles []ui.Option[int]
				for _, angle := range []int{90, 180, 270} {
					angles = append(angles, ui.Option[int]{Value: angle, Label: locales.RotationLabel(cx, angle),
						Disabled: func() bool { return e.active.Get() != idle }, Content: core.Text{Content: strconv.Itoa(angle) + "°"}})
				}
				return angles
			},
			Value: e.rotation.Get,
			OnChange: func(angle int) {
				e.clearResult()
				e.rotation.Set(angle)
			},
			TabStyle: core.Style{MinHeight: core.Pt(36)},
		})
	case request.ExtractPDF:
		hint = locales.ChoosePages
	case request.DeletePDF:
		hint = locales.ChooseDelete
	case request.OrganizePDF:
		hint = locales.ChooseOrganize
		options = e.organizeControls()
	}
	if e.tool == request.RotatePDF || e.tool == request.ExtractPDF || e.tool == request.DeletePDF || e.tool == request.OrganizePDF {
		countText = func() string { return locales.PageSelected(cx, len(e.selected.Get())) }
	}
	return hint, append(options, core.Text{Class: mutedClass, Role: core.RoleStatus, ContentFunc: countText})
}

type pageList struct {
	openPreview func()
	editor      *editor
	preview     *previewSession
	ref         *core.Ref
	rows        map[*core.Ref]func() int
	target      *core.Signal[int]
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
	if e.tool == request.OrganizePDF {
		l.rows[ref] = page
		cx.Cleanup(func() { delete(l.rows, ref) })
	}
	thumb := core.NewMemo(cx, func() renderedPage { return p.thumbnail(page()) })
	pageLabel := func() string { return locales.Page(cx, page()) }
	retry := button(cx, locales.RetryPreview, true, func() { p.retry(page()) })
	retry.LabelFunc = func() string { return locales.RetryPage(cx, page()) }
	retry.Disabled = func() bool { return e.active.Get() != idle }
	controls := []core.Node{
		core.Text{ContentFunc: pageLabel, Style: core.Style{FontWeight: core.FontWeightBold}},
		core.Show{When: func() bool { return thumb.Get().failed }, Then: func(_ *core.Scope) core.Node { return retry }},
	}
	switch e.tool {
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
				return e.pageCheckbox(label, page)
			},
		})
	case request.OrganizePDF:
		moveUp := ui.IconButton{Icon: lucide.ChevronUp, Size: 36, IconSize: 18,
			LabelFunc: func() string { return locales.MovePageUp(cx, page()) },
			OnPress:   func() { e.movePage(page(), row.Index()-1) },
			Disabled:  func() bool { return e.active.Get() != idle || row.First() }}
		moveDown := ui.IconButton{Icon: lucide.ChevronDown, Size: 36, IconSize: 18,
			LabelFunc: func() string { return locales.MovePageDown(cx, page()) },
			OnPress:   func() { e.movePage(page(), row.Index()+1) },
			Disabled:  func() bool { return e.active.Get() != idle || row.Last() }}
		controls = append(controls, core.Show{
			When: func() bool { return row.Count() > 1 },
			Then: func(view *core.Scope) core.Node {
				return core.View{Style: actionRow.Merge(core.Style{Gap: 3}), Children: []core.Node{l.dragHandle(view, page), moveUp, moveDown}}
			},
		})
		fallthrough
	case request.RotatePDF, request.ExtractPDF, request.DeletePDF, request.CropPDF, request.NumberPDF, request.WatermarkPDF, request.ResizePDF, request.HalvePDF, request.EmbeddedImages, request.OCRPDF, request.PDFToExcel:
		label := func() string {
			if e.selected.Get()[page()] {
				return locales.DeselectPage(cx, page())
			}
			return locales.SelectPage(cx, page())
		}
		controls = append(controls, e.pageCheckbox(label, page))
	}

	return core.View{
		Ref: ref, TestID: "page-row",
		Class: "border-b " + dividerClass,
		ClassFunc: func() string {
			if target := l.target.Get(); target != 0 && target == page() {
				return "border-blue-600 bg-blue-100 dark:border-blue-300 dark:bg-slate-700"
			}
			if e.current.Get() == page() {
				return "bg-blue-50 dark:bg-blue-950"
			}
			return ""
		},
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7, Padding: core.All(6)},
		Children: []core.Node{
			core.View{Class: "rounded bg-slate-100 focus-visible:border-blue-600 border border-transparent dark:bg-slate-800 dark:focus-visible:border-blue-300",
				TestID:    "preview-thumbnail",
				Role:      core.RoleButton,
				LabelFunc: func() string { return locales.PreviewPage(cx, page()) },
				Pressed:   func() bool { return e.current.Get() == page() },
				OnPress: func(core.PressEvent) {
					e.current.Set(page())
					if l.openPreview != nil {
						l.openPreview()
					}
				},
				Style: core.Style{Width: core.Pt(thumbnailSide), Height: core.Pt(thumbnailSide),
					AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Cursor: core.CursorPointer, FlexShrink: core.NoShrink},
				Children: []core.Node{core.Dynamic(func(_ *core.Scope) core.Node {
					image := thumb.Get()
					if image.image != nil {
						return core.Image{
							TestID: "page-thumbnail", ElementsHidden: true, Source: *image.image, ResizeMode: core.Contain,
							StyleFunc: func() core.Style {
								style := core.Style{Width: core.Pt(thumbnailSide - 8), Height: core.Pt(thumbnailSide - 8), PointerEvents: core.PointerEventsNone}
								style.Transform = core.Transform{Rotate: float32(e.pageRotation(page()))}
								return style
							},
						}
					}
					text := message(locales.PreviewLoading)
					if image.failed {
						text = locales.PreviewUnavailable
					}
					return core.Text{Class: mutedClass, ContentFunc: func() string { return text(cx) }, PointerEvents: core.PointerEventsNone,
						Style: core.Style{FontSize: 12, TextAlign: core.TextAlignCenter, Width: core.Pct(90)}}
				})}},
			core.View{Style: core.Style{Gap: 6, FlexGrow: 1, FlexShrink: core.Shrink(1), AlignItems: core.AlignStart}, Children: controls},
		},
	}
}

func (e *editor) pageCheckbox(label func() string, page func() int) ui.Checkbox {
	return ui.Checkbox{
		TextFunc: label, Checked: func() bool { return e.selected.Get()[page()] },
		Disabled: func() bool { return e.active.Get() != idle },
		OnChange: func(bool) { e.toggle(page()) },
		Style:    core.Style{MinHeight: core.Pt(44), MaxWidth: core.Pct(100)},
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
