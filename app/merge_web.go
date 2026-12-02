//go:build js && wasm

package main

import (
	"context"
	"io"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
)

func release(_ []core.File) {}

var offlineMessages = map[string]message{
	"unsupported": locales.OfflineUnsupported,
	"preparing":   locales.OfflinePreparing,
	"ready":       locales.OfflineReady,
	"failed":      locales.OfflineFailed,
}

func prepareOffline(cx *core.Scope, setStatus func(message)) {
	bridge := js.Global().Get("pdfWorkbench")
	if bridge.IsUndefined() {
		return
	}
	report := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if text := offlineMessages[args[0].String()]; text != nil {
			cx.Post(func() { setStatus(text) })
		}
		return nil
	})
	stop := bridge.Call("prepare", report)
	cx.Cleanup(func() {
		stop.Invoke()
		report.Release()
	})
}

func merge(ctx, _ context.Context, _ string, files []core.File) (*output, error) {
	bridge := js.Global().Get("pdfWorkbench")
	if bridge.IsUndefined() {
		return nil, failure.Code("engineUnavailable")
	}
	scratch := make([]byte, 1<<20)
	inputs := make([]any, 0, len(files))
	remaining := int64(limits.MaxBytes)
	for _, file := range files {
		buffer, err := readBuffer(ctx, file, scratch, remaining)
		if err != nil {
			return nil, err
		}
		remaining -= int64(buffer.Get("byteLength").Int())
		inputs = append(inputs, buffer)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	done := make(chan js.Value, 1)
	callback := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- args[0]
		return nil
	})
	stop := bridge.Call("merge", inputs, callback)
	defer callback.Release()
	defer stop.Invoke()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case message := <-done:
		if err := message.Get("error"); err.Type() == js.TypeString {
			return nil, failure.Code(err.String())
		}
		buf := js.Global().Get("Uint8Array").New(message.Get("result"))
		data := make([]byte, buf.Length())
		js.CopyBytesToGo(data, buf)
		return &output{save: core.SaveOptions{Name: "merged.pdf", MIME: "application/pdf", Data: data}}, nil
	}
}

func readBuffer(ctx context.Context, file core.File, scratch []byte, remaining int64) (js.Value, error) {
	src, err := file.Open()
	if err != nil {
		return js.Undefined(), fileError(locales.OpenFailed, file.Name, err)
	}
	defer src.Close()

	if file.Size > remaining {
		return js.Undefined(), limits.ErrSize
	}
	data := js.Global().Get("Uint8Array").New(int(file.Size))
	for offset, size := 0, data.Length(); offset < size; {
		if err := ctx.Err(); err != nil {
			return js.Undefined(), err
		}
		dst := scratch[:min(len(scratch), size-offset)]
		n, err := io.ReadFull(src, dst)
		if err != nil {
			return js.Undefined(), fileError(locales.ReadFailed, file.Name, err)
		}
		js.CopyBytesToJS(data.Call("subarray", offset, offset+n), dst)
		offset += n
	}
	return data.Get("buffer"), nil
}
