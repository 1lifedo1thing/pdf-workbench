package main

import (
	"encoding/json"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/catalog"
	"pdfworkbench/internal/document/request"
)

const favoritesKey = "favorite-tools"

var filledFavoriteStar = core.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">
  <polygon points="12,2 15.1,8.3 22,9.3 17,14.2 18.2,21 12,17.8 5.8,21 7,14.2 2,9.3 8.9,8.3"
    fill="currentColor" stroke="currentColor" stroke-width="2" stroke-linejoin="round"/>
</svg>`))

type toolGroup struct {
	title message
	tools []request.Tool
}

func availableToolGroups() []toolGroup {
	const (
		organize = iota
		importPDF
		exportPDF
		edit
		layout
		protect
		inspect
	)
	groups := []toolGroup{
		{title: locales.OrganizeTools}, {title: locales.ImportTools},
		{title: locales.ExportTools}, {title: locales.EditTools},
		{title: locales.LayoutTools}, {title: locales.SecurityTools}, {title: locales.InspectTools},
	}
	for _, item := range catalog.All() {
		id := request.Tool(item.ID)
		if _, ok := toolCopyByID[id]; !ok {
			continue
		}
		_, convert := id.Conversion()
		_, imageImport := id.ImageImportKind()
		_, imageExport := id.ImageExportKind()
		_, textExport := id.TextExportKind()
		if item.Status != "available" && !convert && !imageImport && !imageExport && !textExport {
			continue
		}
		var group int
		switch {
		case convert || imageImport:
			group = importPDF
		case imageExport || textExport || id == request.PDFToText || id == request.PDFToExcel || id == request.InvoiceToExcel || id == request.EmbeddedImages:
			group = exportPDF
		case id == request.InfoPDF || id == request.SearchPDF:
			group = inspect
		case id == request.ResizePDF || id == request.NUpPDF || id == request.BookletPDF || id == request.HalvePDF:
			group = layout
		case id == request.ProtectPDF || id == request.UnlockPDF || id == request.RedactPDF:
			group = protect
		case id == request.MergePDF || id == request.SplitPDF || id == request.ExtractPDF ||
			id == request.DeletePDF || id == request.RotatePDF || id == request.OrganizePDF:
			group = organize
		default:
			group = edit
		}
		groups[group].tools = append(groups[group].tools, id)
	}
	return groups
}

type toolMenu struct {
	groups    []toolGroup
	favorites *core.Signal[[]request.Tool]
	toggle    func(request.Tool)
}

func newToolMenu(cx *core.Scope) toolMenu {
	groups := availableToolGroups()
	available := make(map[request.Tool]bool)
	for _, group := range groups {
		for _, id := range group.tools {
			available[id] = true
		}
	}
	storage := cx.Storage()
	saveFavorites := func(ids []request.Tool) {
		if len(ids) == 0 {
			storage.RemoveItem(favoritesKey)
		} else if data, err := json.Marshal(ids); err == nil {
			_ = storage.SetItem(favoritesKey, string(data))
		}
	}
	var saved, initial []request.Tool
	if value, ok := storage.GetItem(favoritesKey); ok && json.Unmarshal([]byte(value), &saved) == nil {
		for _, id := range saved {
			if id == request.ReorderPDF {
				id = request.OrganizePDF
			}
			if available[id] && !slices.Contains(initial, id) {
				initial = append(initial, id)
			}
		}
		if !slices.Equal(saved, initial) {
			saveFavorites(initial)
		}
	}
	favorites := core.NewSignalFunc(cx, initial, slices.Equal)
	return toolMenu{groups: groups, favorites: favorites, toggle: func(id request.Tool) {
		if !available[id] {
			return
		}
		next := slices.Clone(favorites.GetUntracked())
		if i := slices.Index(next, id); i >= 0 {
			next = slices.Delete(next, i, i+1)
		} else {
			next = append([]request.Tool{id}, next...)
		}
		favorites.Set(next)
		saveFavorites(next)
	}}
}

func (m toolMenu) sections() []toolGroup {
	pinned := m.favorites.Get()
	sections := make([]toolGroup, 0, len(m.groups)+1)
	if len(pinned) > 0 {
		sections = append(sections, toolGroup{title: locales.FavoriteTools, tools: pinned})
	}
	for _, group := range m.groups {
		var tools []request.Tool
		for _, id := range group.tools {
			if !slices.Contains(pinned, id) {
				tools = append(tools, id)
			}
		}
		if len(tools) > 0 {
			sections = append(sections, toolGroup{title: group.title, tools: tools})
		}
	}
	return sections
}

func (m toolMenu) favoriteButton(cx *core.Scope, id request.Tool) core.Node {
	colors := ui.ColorsOf(cx)
	pinned := func() bool { return slices.Contains(m.favorites.Get(), id) }
	return ui.IconButton{
		Icon: func() *core.SVG {
			if pinned() {
				return filledFavoriteStar
			}
			return lucide.Star()
		},
		Size: 36, IconSize: 19, TestID: "toggle-favorite", Selected: pinned,
		LabelFunc: func() string {
			if pinned() {
				return locales.RemoveFavorite(cx)
			}
			return locales.AddFavorite(cx)
		},
		Tint: func() core.Color {
			if pinned() {
				return colors.Accent()
			}
			return colors.Text()
		},
		OnPress: func() { m.toggle(id) },
	}
}
