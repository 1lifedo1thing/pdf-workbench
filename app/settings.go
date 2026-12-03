package main

import (
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
)

const (
	appearanceKey = "appearance"
	projectURL    = "https://hanxi.cc/pdf-workbench/"
	sourceURL     = "https://github.com/hanxi/pdf-workbench"
	releasesURL   = sourceURL + "/releases"
)

func prepareAppearance(cx *core.Scope) func(core.Appearance) {
	storage := cx.Storage()
	switch mode, _ := storage.GetItem(appearanceKey); mode {
	case "light":
		cx.SetAppearance(core.AppearanceLight)
	case "dark":
		cx.SetAppearance(core.AppearanceDark)
	}
	return func(mode core.Appearance) {
		cx.SetAppearance(mode)
		switch mode {
		case core.AppearanceLight:
			_ = storage.SetItem(appearanceKey, "light")
		case core.AppearanceDark:
			_ = storage.SetItem(appearanceKey, "dark")
		default:
			storage.RemoveItem(appearanceKey)
		}
	}
}

func settingsView(cx *core.Scope, compact bool, chooseLanguage func(string), chooseAppearance func(core.Appearance),
	build releaseBuild, updates *core.Signal[updateResult], check func(), offline *core.Signal[message], busy func() bool) core.Node {
	colors := ui.ColorsOf(cx)
	var presentation base.Presentation
	if compact {
		presentation = base.PresentSheet
	}
	selectStyle := core.Style{Width: core.Pt(132)}
	version := func() string {
		if build.stable {
			return locales.SettingsVersion(cx, build.version)
		}
		if build.version == "" {
			return locales.SettingsDevelopment(cx)
		}
		if build.revision == "" {
			return locales.SettingsDevelopmentVersion(cx, build.version)
		}
		return locales.SettingsDevelopmentVersion(cx, build.version+" ("+shortRevision(build.revision)+")")
	}
	link := func(title message, icon func() *core.SVG, url string) core.Node {
		return ui.FormRow{TitleFunc: func() string { return title(cx) }, Icon: icon,
			OnPress: func() { cx.OpenURL(url, nil) }}
	}

	preferences := ui.FormSection{TitleFunc: func() string { return locales.SettingsGeneral(cx) }, Children: []core.Node{
		ui.FormRow{TitleFunc: func() string { return locales.SettingsLanguage(cx) },
			Control: ui.Select[string]{
				Options: []ui.Option[string]{{Value: chinese, Label: "简体中文"}, {Value: english, Label: "English"}},
				Value:   func() string { return i18n.Language(cx) }, OnChange: chooseLanguage, Presentation: presentation,
				LabelFunc: func() string { return locales.SettingsLanguage(cx) }, Style: selectStyle, TestID: "settings-language",
			}},
		ui.FormRow{TitleFunc: func() string { return locales.SettingsAppearance(cx) },
			Control: ui.Select[core.Appearance]{
				OptionsFunc: func() []ui.Option[core.Appearance] {
					return []ui.Option[core.Appearance]{
						{Value: core.AppearanceSystem, Label: locales.AppearanceSystem(cx)},
						{Value: core.AppearanceLight, Label: locales.AppearanceLight(cx)},
						{Value: core.AppearanceDark, Label: locales.AppearanceDark(cx)},
					}
				},
				Value: cx.Env().Appearance, OnChange: chooseAppearance, Presentation: presentation,
				LabelFunc: func() string { return locales.SettingsAppearance(cx) }, Style: selectStyle, TestID: "settings-appearance",
			}},
	}}
	aboutRows := []core.Node{
		ui.FormRow{TitleFunc: func() string { return locales.AppName(cx) }, LeadingWidth: 28,
			Leading:    core.Image{Source: brandMark, ResizeMode: core.Contain, ElementsHidden: true, Style: core.Style{Width: core.Pt(28), Height: core.Pt(28)}},
			DetailFunc: version},
	}
	if builtAt, err := time.Parse(time.RFC3339, build.builtAt); err == nil {
		aboutRows = append(aboutRows, ui.FormRow{
			TitleFunc: func() string { return locales.SettingsBuildTime(cx) },
			Detail:    builtAt.UTC().Format("2006-01-02 15:04:05 MST"),
		})
	}
	about := ui.FormSection{TitleFunc: func() string { return locales.SettingsAbout(cx) },
		FooterFunc: func() string { return locales.SettingsLocalProcessing(cx) }, Children: append(aboutRows,
			link(locales.SettingsWebsite, lucide.Globe, projectURL),
			link(locales.SettingsSource, lucide.CodeXml, sourceURL),
			link(locales.SettingsLicense, lucide.Scale, sourceURL+"/blob/main/LICENSE"),
		)}
	release := ui.FormSection{TitleFunc: func() string { return locales.SettingsUpdates(cx) }, Children: []core.Node{
		ui.FormRow{TitleFunc: func() string { return locales.CheckUpdates(cx) }, DetailFunc: func() string { return updates.Get().text(cx, build) },
			Icon: lucide.RefreshCw, TestID: "check-updates", Disabled: func() bool { return updates.Get().state == updateChecking },
			OnPress: check},
		core.Show{When: func() bool { return updates.Get().state == updateAvailable }, Then: func(_ *core.Scope) core.Node {
			return link(locales.OpenUpdate, lucide.Download, releasesURL+"/tag/"+updates.GetUntracked().tag)
		}, Else: func(_ *core.Scope) core.Node {
			return link(locales.ReleaseHistory, lucide.ExternalLink, releasesURL)
		}},
	}}
	row, dialog := webCacheSettings(cx, busy)
	if row != nil {
		release.Children = append(release.Children, row)
	}
	children := []core.Node{preferences, about, release, statusText(cx, offline)}
	if dialog != nil {
		children = append(children, dialog)
	}
	return core.Scroll{TestID: "settings-page", Style: fill, StyleFunc: ui.Filled(colors.Background), Children: []core.Node{
		core.View{Style: core.Style{Width: core.Pct(100), MaxWidth: core.Pt(620), AlignSelf: core.AlignCenter, Gap: 18, Padding: core.All(16)},
			Children: children},
	}}
}
