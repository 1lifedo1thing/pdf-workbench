package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"

	"golang.org/x/image/draw"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/catalog"
	"pdfworkbench/internal/document/request"
)

const (
	tabletWidth = 600
	wideWidth   = 1024
	contentMax  = 1160
	panelClass  = "rounded-2xl border border-slate-200 bg-white dark:border-slate-700 dark:bg-slate-900"
	mutedClass  = "text-slate-600 dark:text-slate-300"
	accentClass = "text-blue-700 dark:text-blue-300"
)

type toolCopy struct {
	title, description message
}

var toolCopyByID = map[request.Tool]toolCopy{
	request.MergePDF:   {locales.MergeTitle, locales.MergeDescription},
	request.SplitPDF:   {locales.SplitTitle, locales.SplitDescription},
	request.ExtractPDF: {locales.ExtractTitle, locales.ExtractDescription},
	request.DeletePDF:  {locales.DeleteTitle, locales.DeleteDescription},
	request.RotatePDF:  {locales.RotateTitle, locales.RotateDescription},
	request.ReorderPDF: {locales.ReorderTitle, locales.ReorderDescription},
}

//go:embed assets/BrandMark.png
var brandPNG []byte

var brandMark = func() core.ImageSource {
	mark, err := png.Decode(bytes.NewReader(brandPNG))
	if err != nil {
		panic(err)
	}
	pixels := image.NewRGBA(image.Rect(0, 0, 60, 60))
	draw.ApproxBiLinear.Scale(pixels, pixels.Bounds(), mark, mark.Bounds(), draw.Over, nil)
	return core.ImageSource{Pixels: pixels}
}()

func Root(cx *core.Scope) core.Node {
	chooseLanguage := prepareLanguage(cx)
	tool := core.NewSignal[request.Tool](cx, "")
	offline := core.NewSignalFunc[message](cx, nil, nil)
	prepareOffline(cx, offline.Set)

	return core.Scroll{
		Class: "flex-1 bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100",
		Children: []core.Node{core.View{
			StyleFunc: func() core.Style {
				padding := core.Points(16)
				if cx.Env().Window().Width >= tabletWidth {
					padding = 28
				}
				return core.Style{Width: core.Pct(100), MaxWidth: core.Pt(contentMax), AlignSelf: core.AlignCenter,
					Padding: core.All(padding), PaddingEnv: core.EnvAll(core.EnvSafeArea), Gap: 20}
			},
			Children: []core.Node{
				core.View{Class: "border-b border-slate-200 dark:border-slate-700", Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Wrap: core.Wrap, Gap: 8, Padding: core.Edges{Bottom: 12}},
					Children: []core.Node{
						core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1, FlexShrink: 1, AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{
							core.Image{Source: brandMark, ResizeMode: core.Contain, ElementsHidden: true, Style: core.Style{Width: core.Pt(30), Height: core.Pt(30)}},
							core.Text{ContentFunc: func() string { return locales.AppName(cx) }, Style: core.Style{FontSize: 19, FontWeight: core.FontWeightBold}},
						}},
						core.Dynamic(func(_ *core.Scope) core.Node { return languageButton(cx, chooseLanguage) }),
					}},
				statusText(cx, offline),
				core.Dynamic(func(view *core.Scope) core.Node {
					if id := tool.Get(); id != "" {
						return newEditor(view, id).view(func() { tool.Set("") })
					}
					return home(view, tool.Set)
				}),
			},
		}},
	}
}

func home(cx *core.Scope, choose func(request.Tool)) core.Node {
	var tiles []core.Node
	for _, item := range catalog.Available() {
		id := request.Tool(item.ID)
		copy := toolCopyByID[id]
		tiles = append(tiles, core.View{
			Class: panelClass + " hover:bg-blue-50 focus-visible:border-blue-600 dark:hover:bg-slate-800 dark:focus-visible:border-blue-300",
			Style: core.Style{Gap: 8, Padding: core.All(18), MinHeight: core.Pt(108), Cursor: core.CursorPointer},
			Role:  core.RoleButton, TestID: string(id),
			LabelFunc: func() string { return copy.title(cx) },
			HintFunc:  func() string { return copy.description(cx) },
			OnPress:   func(core.PressEvent) { choose(id) },
			Children: []core.Node{
				core.Text{Class: accentClass, ContentFunc: func() string { return copy.title(cx) }, Style: core.Style{FontSize: 18, FontWeight: core.FontWeightBold}},
				core.Text{Class: mutedClass, ContentFunc: func() string { return copy.description(cx) }},
			},
		})
	}
	return core.View{Style: core.Style{Gap: 18}, Children: []core.Node{
		core.View{Class: "rounded-2xl border border-blue-200 bg-blue-50 dark:border-slate-700 dark:bg-slate-900", Style: core.Style{Padding: core.All(20), Gap: 6}, Children: []core.Node{
			heading(cx, locales.ToolsHeading, 1),
			core.Text{Class: mutedClass, ContentFunc: func() string { return locales.HomeIntro(cx) }},
		}},
		core.View{TestID: "tool-grid", StyleFunc: func() core.Style {
			columns := core.GridTracks("minmax(0, 1fr)")
			switch w := cx.Env().Window().Width; {
			case w >= wideWidth:
				columns = "repeat(3, minmax(0, 1fr))"
			case w >= tabletWidth:
				columns = "repeat(2, minmax(0, 1fr))"
			}
			return core.Style{Display: core.DisplayGrid, GridTemplateColumns: columns, Gap: 12}
		}, Children: tiles},
	}}
}

func heading(cx *core.Scope, label message, level int) core.Node {
	size := core.Points(18)
	if level == 1 {
		size = 29
	}
	return core.Text{ContentFunc: func() string { return label(cx) },
		Role: core.RoleHeader, AccessibilityLevel: func() int { return level },
		Style: core.Style{FontWeight: core.FontWeightBold, FontSize: size}}
}

func button(cx *core.Scope, label message, secondary bool, press func()) ui.Button {
	variant := ui.ButtonPrimary
	if secondary {
		variant = ui.ButtonSecondary
	}
	return ui.Button{TextFunc: func() string { return label(cx) }, OnPress: press, Variant: variant,
		Size: ui.SizeLarge, Style: core.Style{MinHeight: core.Pt(44), MaxWidth: core.Pct(100)}}
}

func statusText(cx *core.Scope, value *core.Signal[message]) core.Text {
	return core.Text{
		Class: mutedClass, Role: core.RoleStatus,
		ContentFunc: func() string {
			if status := value.Get(); status != nil {
				return status(cx)
			}
			return ""
		},
		StyleFunc: func() core.Style {
			if value.Get() == nil {
				return core.Style{Display: core.DisplayNone}
			}
			return core.Style{FontSize: 14}
		},
	}
}

func main() { nsgo.Run(Root) }
