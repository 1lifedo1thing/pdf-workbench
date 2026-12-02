package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
)

const (
	languageKey = "language"
	chinese     = "zh-Hans"
	english     = "en"
)

func prepareLanguage(cx *core.Scope) func(string) {
	storage := cx.Storage()
	choose := func(lang string) {
		cx.SetLocale(lang)
		_ = storage.SetItem(languageKey, lang)
		updateLanguageURL(lang)
	}

	switch requestedLanguage() {
	case english:
		choose(english)
	case chinese, "zh-CN":
		choose(chinese)
	default:
		if lang, ok := storage.GetItem(languageKey); ok && (lang == chinese || lang == english) {
			cx.SetLocale(lang)
		}
	}

	cx.Effect(func() {
		cx.SetTitle(locales.AppName(cx))
		setPageLanguage(i18n.Language(cx))
	})
	return choose
}

func languageButton(cx *core.Scope, choose func(string)) ui.Button {
	lang, label := english, "English"
	if i18n.Language(cx) == english {
		lang, label = chinese, "简体中文"
	}
	return ui.Button{Text: label, Variant: ui.ButtonSecondary, OnPress: func() { choose(lang) }}
}
