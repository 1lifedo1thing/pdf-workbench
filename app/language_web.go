//go:build js && wasm

package main

import "syscall/js"

func requestedLanguage() string {
	page := js.Global().Get("location")
	query := js.Global().Get("URLSearchParams").New(page.Get("search"))
	lang := query.Call("get", "lang")
	if lang.Type() == js.TypeString {
		return lang.String()
	}
	return ""
}

func updateLanguageURL(lang string) {
	global := js.Global()
	url := global.Get("URL").New(global.Get("location").Get("href"))
	url.Get("searchParams").Call("set", "lang", lang)
	history := global.Get("history")
	history.Call("replaceState", history.Get("state"), "", url)
}

func setPageLanguage(lang string) {
	js.Global().Get("document").Get("documentElement").Set("lang", lang)
}
