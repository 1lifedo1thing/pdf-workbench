//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func release(_ []core.File) {}

var offlineMessages = map[string]message{
	"preparing": locales.OfflinePreparing,
	"ready":     locales.OfflineReady,
	"failed":    locales.OfflineFailed,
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
	for _, file := range files {
		buffer, err := readBuffer(ctx, file, scratch)
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, buffer)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if kind, conversion := task.Tool.Conversion(); conversion && kind == "" && len(inputs) == 1 {
		buffer := inputs[0].(js.Value)
		head := js.Global().Get("Uint8Array").New(buffer, 0, min(12, buffer.Get("byteLength").Int()))
		var data [12]byte
		n := js.CopyBytesToGo(data[:], head)
		task.UseImageConversion(data[:n])
	}

	done := make(chan js.Value, 1)
	callback := js.FuncOf(func(_ js.Value, args []js.Value) any {
		msg := args[0]
		if total := msg.Get("total"); total.Type() == js.TypeNumber {
			if task.Progress != nil {
				task.Progress(msg.Get("done").Int(), total.Int())
			}
			return nil
		}
		done <- msg
		return nil
	})
	options, err := json.Marshal(task)
	if err != nil {
		return nil, err
	}
	_, conversion := task.Tool.Conversion()
	stop := bridge.Call("generate", inputs, string(options), conversion, callback)
	defer callback.Release()
	defer stop.Invoke()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case message := <-done:
		if err := message.Get("error"); err.Type() == js.TypeString {
			return nil, failure.Code(err.String())
		}
		original := message.Get("originalUsed").Bool()
		var warnings []request.ConversionWarning
		if data := message.Get("warnings"); data.Type() == js.TypeObject {
			for i := range data.Length() {
				warnings = append(warnings, request.ConversionWarning(data.Index(i).String()))
			}
		}
		return &output{
			originalUsed: original, partial: message.Get("partial").Truthy(), originalBytes: int64(message.Get("originalBytes").Float()), outputBytes: int64(message.Get("outputBytes").Float()),
			warnings: warnings,
			save:     core.SaveOptions{Name: downloadName(message.Get("name").String(), original, files), MIME: message.Get("mime").String(), Data: bufferBytes(message.Get("result"))},
		}, nil
	}
}

func readBuffer(ctx context.Context, file core.File, scratch []byte) (buffer js.Value, err error) {
	if file.Size < 0 {
		return js.Undefined(), fileError(locales.ReadFailed, file.Name, fmt.Errorf("negative file size: %d", file.Size))
	}
	if err := ctx.Err(); err != nil {
		return js.Undefined(), err
	}
	src, err := file.Open()
	if err != nil {
		return js.Undefined(), fileError(locales.OpenFailed, file.Name, err)
	}
	defer src.Close()

	// The browser can reject a buffer allocation for a large local file.
	defer func() {
		switch cause := recover().(type) {
		case nil:
		case js.Error:
			buffer, err = js.Undefined(), fileError(locales.ReadFailed, file.Name, cause)
		default:
			panic(cause)
		}
	}()
	data := js.Global().Get("Uint8Array").New(file.Size)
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

func renderResultImage(ctx context.Context, file core.File, side int) ([]byte, error) {
	out, err := generate(ctx, ctx, "", []core.File{file}, request.Task{Tool: request.PreviewImage, PreviewSide: side})
	if err != nil {
		return nil, err
	}
	return out.save.Data, nil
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
	p := &webPreview{ctx: ctx, messages: make(chan js.Value, 2)}
	p.callback = js.FuncOf(func(_ js.Value, args []js.Value) any {
		p.messages <- args[0]
		return nil
	})
	p.worker = bridge.Call("preview", p.callback)
	buffer, err := readBuffer(ctx, file, make([]byte, 1<<20))
	if err != nil {
		p.Close()
		return nil, 0, err
	}
	p.worker.Call("open", buffer)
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

func (p *webPreview) Render(page, side int, geometry bool) ([]byte, core.Size, error) {
	if p.failed != nil {
		return nil, core.Size{}, p.failed
	}
	p.worker.Call("render", page, side, geometry)
	reply, err := p.read()
	if err != nil {
		return nil, core.Size{}, err
	}
	var size core.Size
	if geometry {
		size = core.Size{Width: core.Points(reply.Get("width").Float()), Height: core.Points(reply.Get("height").Float())}
	}
	return bufferBytes(reply.Get("image")), size, nil
}

func (p *webPreview) Close() {
	p.worker.Call("close")
	p.callback.Release()
}
