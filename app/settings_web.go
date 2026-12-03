//go:build js && wasm

package main

import (
	"syscall/js"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
)

func webCacheSettings(cx *core.Scope, busy func() bool) (core.Node, core.Node) {
	bridge := js.Global().Get("pdfWorkbench")
	if bridge.IsUndefined() || bridge.Get("clearCache").Type() != js.TypeFunction {
		return nil, nil
	}
	confirm := core.NewSignal(cx, false)
	clearing := core.NewSignal(cx, false)
	failed := core.NewSignal(cx, false)
	clear := func() {
		clearing.Set(true)
		failed.Set(false)
		var report js.Func
		report = js.FuncOf(func(_ js.Value, args []js.Value) any {
			defer report.Release()
			if !args[0].Bool() {
				cx.Post(func() {
					clearing.Set(false)
					failed.Set(true)
				})
			}
			return nil
		})
		bridge.Call("clearCache", report)
	}
	row := ui.FormRow{
		TitleFunc: func() string { return locales.ClearCache(cx) },
		DetailFunc: func() string {
			if clearing.Get() {
				return locales.ClearingCache(cx)
			}
			if failed.Get() {
				return locales.ClearCacheFailed(cx)
			}
			return ""
		},
		Icon: lucide.Eraser, TestID: "clear-cache", Disabled: func() bool { return busy() || clearing.Get() },
		OnPress: func() { confirm.Set(true) },
	}
	dialog := ui.AlertDialog{
		Open:            confirm.Get,
		OnOpenChange:    func(open bool, _ base.Reason) { confirm.Set(open) },
		TitleFunc:       func() string { return locales.ClearCache(cx) },
		DescriptionFunc: func() string { return locales.ClearCacheConfirm(cx) },
		Actions: []ui.AlertAction{
			{TextFunc: func() string { return locales.CancelTask(cx) }, Role: core.AlertCancel, Variant: ui.ButtonSecondary},
			{TextFunc: func() string { return locales.ClearCacheReload(cx) }, Role: core.AlertDestructive,
				Variant: ui.ButtonDanger, TestID: "confirm-clear-cache", OnPress: clear},
		},
	}
	return row, dialog
}
