package main

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/mobile"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/request"
)

var fill = ui.FillRest

type workbenchPage uint8

const (
	toolsPage workbenchPage = iota
	editorPage
	previewPage
)

const (
	toolsTab = iota
	settingsTab
)

type toolChange struct {
	next request.Tool
	open bool
}

func Root(cx *core.Scope) core.Node {
	chooseLanguage := prepareLanguage(cx)
	chooseAppearance := prepareAppearance(cx)
	menu := newToolMenu(cx)
	tab := core.NewSignal(cx, toolsTab)
	showSettings := func() { tab.Set(settingsTab) }
	settingsOpen := func() bool { return tab.Get() == settingsTab }
	build := releaseBuild{version: core.App().Version, revision: buildRevision, builtAt: buildTime, stable: buildChannel == "stable"}
	updates := core.NewSignal(cx, updateResult{})
	check := func() {
		if updates.GetUntracked().state == updateChecking {
			return
		}
		updates.Set(updateResult{state: updateChecking})
		ctx := cx.Context()
		go func() {
			result := checkForUpdate(ctx, build.endpoint(), build)
			cx.Post(func() { updates.Set(result) })
		}()
	}
	offline := core.NewSignalFunc[message](cx, nil, nil)
	prepareOffline(cx, offline.Set)

	current := core.NewSignal[*editor](cx, nil)
	pending := core.NewSignal(cx, toolChange{})
	wide := core.NewMemo(cx, func() bool { return cx.Env().Window().Width >= wideWidth })
	nav := base.NewNav(cx, toolsPage)
	busy := func() bool {
		e := current.Get()
		return e != nil && e.active.Get() != idle
	}
	settings := func(view *core.Scope, compact bool) core.Node {
		return settingsView(view, compact, chooseLanguage, chooseAppearance, build, updates, check, offline, busy)
	}
	commit := func(next request.Tool) {
		// Own the editor from the window scope so it outlives either layout.
		cx.Post(func() {
			if busy() {
				return
			}
			if old := current.GetUntracked(); old != nil {
				if old.tool == next {
					return
				}
				old.cx.Dispose()
			}
			tab.Set(toolsTab)
			nav.PopToRoot()
			if next == "" {
				current.Set(nil)
			} else {
				current.Set(newEditor(cx.Child(), next))
				nav.Push(editorPage)
			}
		})
	}
	choose := func(next request.Tool) {
		e := current.GetUntracked()
		if e != nil && next == e.tool {
			tab.Set(toolsTab)
			return
		}
		if busy() || pending.GetUntracked().open {
			return
		}
		if e != nil {
			if len(e.files.GetUntracked()) > 0 {
				pending.Set(toolChange{next: next, open: true})
				return
			}
		}
		commit(next)
	}

	return core.View{Style: fill, Children: []core.Node{
		core.Dynamic(func(view *core.Scope) core.Node {
			if wide.Get() {
				return desktopWorkbench(view, menu, current.Get, busy, choose, settingsOpen, showSettings,
					core.Func(func(page *core.Scope) core.Node { return settings(page, false) }))
			}
			toolStack := func(_ *core.Scope) core.Node {
				return nav.Stack(fill, func(page *core.Scope, route workbenchPage, _ func() int) base.NavPage {
					switch route {
					case editorPage:
						e := current.GetUntracked()
						goBack := func() { choose("") }
						gear := ui.IconButton{Icon: lucide.Settings, Size: 36, LabelFunc: func() string { return locales.SettingsTitle(page) },
							TestID: "editor-settings", OnPress: showSettings}
						return mobilePage(page, e.toolTitle(),
							ui.NavHeader{OnBack: goBack, BackLabel: locales.AllTools(page), Trailing: []core.Node{menu.favoriteButton(page, e.tool), gear}},
							core.Screen{TestID: "editor-screen", NoPopOnBack: true, NoPopOnSwipe: true, OnBackPress: goBack,
								Children: []core.Node{e.workspace(true, func() { nav.Push(previewPage) })}})
					case previewPage:
						e := current.GetUntracked()
						return mobilePage(page, locales.PreviewHeading, ui.NavHeader{OnBack: func() { nav.Pop(1) }, BackLabel: locales.BackToPages(page)},
							core.Screen{TestID: "preview-screen", Children: []core.Node{e.documentPane()}})
					default:
						return mobilePage(page, locales.AppName, ui.NavHeader{},
							core.Screen{TestID: "tools-screen", Children: []core.Node{toolsIndex(page, menu, choose)}})
					}
				})
			}
			settingsStack := func(page *core.Scope) core.Node {
				page.OnBackPress(func() bool {
					if !settingsOpen() {
						return false
					}
					tab.Set(toolsTab)
					return true
				})
				return core.Stack{Style: fill, Children: []core.Node{mobilePage(page, locales.SettingsTitle, ui.NavHeader{},
					core.Screen{Children: []core.Node{settings(page, true)}})}}
			}
			shell := ui.TabShell{Selected: tab.Get, OnChange: tab.Set, TestID: "mobile-workbench",
				BarHidden: func() bool { return tab.Get() == toolsTab && nav.Depth() > 0 },
				Tabs: []ui.ShellTab{
					{TextFunc: func() string { return locales.ToolsTab(view) }, Icon: lucide.Wrench, SystemIcon: "wrench.and.screwdriver", Content: toolStack},
					{TextFunc: func() string { return locales.SettingsTitle(view) }, Icon: lucide.Settings, SystemIcon: "gearshape", Content: settingsStack},
				}}
			return core.View{Style: fill, StyleFunc: func() core.Style {
				if mobile.IsAvailable(view) {
					return core.Style{}
				}
				return core.Style{PaddingEnv: core.EnvEdges{Top: core.EnvSafeArea}}
			}, Children: []core.Node{shell}}
		}),
		ui.AlertDialog{
			Open: func() bool { return pending.Get().open },
			OnOpenChange: func(open bool, _ base.Reason) {
				if !open {
					pending.Set(toolChange{})
				}
			},
			TitleFunc:       func() string { return locales.ConfirmSwitchTool(cx) },
			DescriptionFunc: func() string { return locales.DiscardWorkspace(cx) },
			Actions: []ui.AlertAction{
				{TextFunc: func() string { return locales.KeepEditing(cx) }, Role: core.AlertCancel, Variant: ui.ButtonSecondary},
				{TextFunc: func() string { return locales.LeaveTool(cx) }, Role: core.AlertDestructive, Variant: ui.ButtonDanger,
					OnPress: func() { commit(pending.GetUntracked().next) }},
			},
		},
	}}
}

func mobilePage(cx *core.Scope, title message, header ui.NavHeader, p core.Screen) base.NavPage {
	p.TitleFunc = func() string { return title(cx) }
	p.Children = []core.Node{core.View{Style: fill, StyleFunc: func() core.Style {
		return core.Style{Padding: core.Edges{Top: ui.NavInset(cx), Bottom: ui.TabBarInset(cx)},
			PaddingEnv: core.EnvEdges{Left: core.EnvSafeArea, Right: core.EnvSafeArea, Bottom: core.EnvSafeArea}}
	}, Children: p.Children}}
	return ui.NavPage(cx, p, header)
}

func toolsIndex(cx *core.Scope, menu toolMenu, choose func(request.Tool)) core.Node {
	return core.Scroll{TestID: "tools-index", Style: fill, Children: []core.Node{
		core.Dynamic(func(_ *core.Scope) core.Node {
			var sections []core.Node
			for _, section := range menu.sections() {
				var rows []core.Node
				for _, id := range section.tools {
					tool := toolCopyByID[id]
					rows = append(rows, ui.FormRow{
						TitleFunc: func() string { return tool.title(cx) }, DetailFunc: func() string { return tool.description(cx) },
						Icon: tool.icon, TileSize: 30, MinHeight: 56, TestID: string(id), OnPress: func() { choose(id) },
					})
				}
				sections = append(sections, ui.FormSection{TitleFunc: func() string { return section.title(cx) }, Children: rows})
			}
			return core.View{Style: core.Style{Gap: 12, Padding: core.All(16)}, Children: sections}
		}),
	}}
}

func desktopWorkbench(cx *core.Scope, menu toolMenu, current func() *editor, busy func() bool, choose func(request.Tool), settingsOpen func() bool, showSettings func(), settings core.Node) core.Node {
	open := core.NewSignal(cx, true)
	cx.OnKey("mod+,", showSettings)
	cx.OnKey("mod+b", func() { open.Set(!open.GetUntracked()) })
	sidebar := ui.Sidebar{
		TestID: "tool-sidebar",
		SectionsFunc: func() []ui.SidebarSection {
			var sections []ui.SidebarSection
			for _, section := range menu.sections() {
				var items []ui.SidebarItem
				for _, id := range section.tools {
					tool := toolCopyByID[id]
					items = append(items, ui.SidebarItem{ID: string(id), Text: tool.title(cx), Icon: tool.icon, TestID: string(id)})
				}
				sections = append(sections, ui.SidebarSection{Title: section.title(cx), Items: items, Collapsible: true})
			}
			return sections
		},
		Selected: func() string {
			if settingsOpen() {
				return ""
			}
			if e := current(); e != nil {
				return string(e.tool)
			}
			return ""
		},
		OnSelect: func(id string) { choose(request.Tool(id)) },
	}
	colors := ui.ColorsOf(cx)
	return ui.SidebarShell{
		TestID: "workbench-shell", Variant: ui.SidebarShellInset,
		Open: open.Get, OnOpenChange: open.Set, ToggleLabel: locales.ToggleTools(cx), ResizeLabel: locales.ResizeTools(cx),
		DefaultWidth: 200, MinWidth: 174, MaxWidth: 246,
		SidebarActions: []core.Node{core.Image{Source: brandMark, ResizeMode: core.Contain, ElementsHidden: true,
			Style: core.Style{Width: core.Pt(24), Height: core.Pt(24)}}},
		Sidebar: []core.Node{core.View{Style: fill, Disabled: func() bool { return busy() && !settingsOpen() }, Children: []core.Node{sidebar}}},
		SidebarFooter: []core.Node{core.View{Style: fill, Children: []core.Node{
			(ui.Button{Icon: lucide.Settings, TextFunc: func() string { return locales.SettingsTitle(cx) },
				Variant: ui.ButtonGhost, TestID: "settings", OnPress: showSettings}),
		}}},
		Header: []core.Node{core.Text{ContentFunc: func() string {
			if settingsOpen() {
				return locales.SettingsTitle(cx)
			}
			if e := current(); e != nil {
				return e.toolTitle()(cx)
			}
			return locales.AppName(cx)
		}, Role: core.RoleHeader, MaxLines: 1, Style: ui.TypeTitle, StyleFunc: ui.Colored(colors.Text)},
			core.Dynamic(func(view *core.Scope) core.Node {
				if e := current(); e != nil && !settingsOpen() {
					return menu.favoriteButton(view, e.tool)
				}
				return nil
			}),
		},
		Content: []core.Node{
			core.View{Style: fill, StyleFunc: func() core.Style {
				if settingsOpen() {
					return core.Style{Display: core.DisplayNone}
				}
				return core.Style{}
			}, Children: []core.Node{core.Dynamic(func(view *core.Scope) core.Node {
				if e := current(); e != nil {
					return e.workspace(false, nil)
				}
				return emptyWorkspace(view, locales.ChooseToolPrompt)
			})}},
			core.Show{When: settingsOpen, Then: func(_ *core.Scope) core.Node { return settings }},
		},
	}
}

func emptyWorkspace(cx *core.Scope, prompt message) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{Style: fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 10, Padding: core.All(16)}),
		Children: []core.Node{ui.Icon(lucide.FileStack, 32, colors.Faint),
			core.Text{ContentFunc: func() string { return prompt(cx) },
				Style: core.Style{FontSize: 15, TextAlign: core.TextAlignCenter}, StyleFunc: ui.Colored(colors.Muted)}}}
}
