//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"io"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/limits"
	"pdfworkbench/internal/document/request"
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

func generate(ctx, _ context.Context, _ string, files []core.File, task request.Task) (*output, error) {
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
	options, err := json.Marshal(task)
	if err != nil {
		return nil, err
	}
	stop := bridge.Call("generate", inputs, string(options), callback)
	defer callback.Release()
	defer stop.Invoke()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case message := <-done:
		if err := message.Get("error"); err.Type() == js.TypeString {
			return nil, failure.Code(err.String())
		}
		format := task.Tool.Format()
		return &output{save: core.SaveOptions{Name: format.Name, MIME: format.MIME, Data: bufferBytes(message.Get("result"))}}, nil
	}
}

func readBuffer(ctx context.Context, file core.File, scratch []byte, remaining int64) (js.Value, error) {
	src, err := file.Open()
	if err != nil {
		return js.Undefined(), fileError(locales.OpenFailed, file.Name, err)
	}
	defer src.Close()

	if file.Size < 0 || file.Size > remaining {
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

func bufferBytes(buffer js.Value) []byte {
	buf := js.Global().Get("Uint8Array").New(buffer)
	data := make([]byte, buf.Length())
	js.CopyBytesToGo(data, buf)
	return data
}

type webPreview struct {
	ctx      context.Context
	worker   js.Value
	callback js.Func
	messages chan js.Value
	failed   error
}

func openPreview(ctx context.Context, file core.File) (previewSource, int, error) {
	bridge := js.Global().Get("pdfWorkbench")
	if bridge.IsUndefined() {
		return nil, 0, failure.Code("engineUnavailable")
	}
	buffer, err := readBuffer(ctx, file, make([]byte, 1<<20), limits.MaxBytes)
	if err != nil {
		return nil, 0, err
	}
	p := &webPreview{ctx: ctx, messages: make(chan js.Value, 2)}
	p.callback = js.FuncOf(func(_ js.Value, args []js.Value) any {
		p.messages <- args[0]
		return nil
	})
	p.worker = bridge.Call("preview", buffer, p.callback)
	reply, err := p.read()
	if err != nil {
		p.Close()
		return nil, 0, err
	}
	return p, reply.Get("pages").Int(), nil
}

func (p *webPreview) read() (js.Value, error) {
	select {
	case <-p.ctx.Done():
		return js.Undefined(), p.ctx.Err()
	case reply := <-p.messages:
		if code := reply.Get("error"); code.Type() == js.TypeString {
			err := failure.Code(code.String())
			if reply.Get("fatal").Truthy() {
				p.failed = stoppedPreviewError{err}
				return js.Undefined(), p.failed
			}
			return js.Undefined(), err
		}
		return reply, nil
	}
}

func (p *webPreview) Render(page int) ([]byte, error) {
	if p.failed != nil {
		return nil, p.failed
	}
	p.worker.Call("render", page)
	reply, err := p.read()
	if err != nil {
		return nil, err
	}
	return bufferBytes(reply.Get("image")), nil
}

func (p *webPreview) Close() {
	p.worker.Call("close")
	p.callback.Release()
}
