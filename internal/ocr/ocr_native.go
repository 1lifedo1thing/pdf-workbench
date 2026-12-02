//go:build !js || !wasm

package ocr

import (
	"context"
	"embed"
	"errors"
	"io"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

//go:embed assets
var assets embed.FS

var compiledModules = wazero.NewCompilationCache()

type nativeEngine struct {
	ctx     context.Context
	runtime wazero.Runtime
	module  api.Module
}

func Open(ctx context.Context, language string) (Engine, error) {
	id, valid := languageID(language)
	if !valid {
		return nil, errors.New("unsupported OCR language")
	}
	wasm, err := assets.ReadFile("assets/ocr.wasm")
	if err != nil {
		return nil, err
	}
	runtime := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithCompilationCache(compiledModules).WithMemoryLimitPages(4096).WithCloseOnContextDone(true))
	e := &nativeEngine{ctx: ctx, runtime: runtime}
	ready := false
	defer func() {
		if !ready {
			e.Close()
		}
	}()
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, runtime); err != nil {
		return nil, err
	}
	e.module, err = runtime.InstantiateWithConfig(ctx, wasm, wazero.NewModuleConfig().
		WithStartFunctions("_initialize").WithStdout(io.Discard).WithStderr(io.Discard))
	if err != nil {
		return nil, err
	}
	args := []uint64{id, 0, 0, 0, 0}
	for i, name := range []string{"eng", "chi_sim"} {
		if (id == 1 && i == 1) || (id == 2 && i == 0) {
			continue
		}
		model, err := assets.ReadFile("assets/" + name + ".traineddata")
		if err != nil {
			return nil, err
		}
		ptr, err := e.store(ctx, model)
		if err != nil {
			return nil, err
		}
		defer e.free(ctx, ptr)
		args[1+2*i], args[2+2*i] = ptr, uint64(len(model))
	}
	status, err := e.module.ExportedFunction("ocr_init").Call(ctx, args...)
	if err != nil {
		return nil, err
	}
	if status[0] != 0 {
		return nil, errors.New("OCR model could not be loaded")
	}
	ready = true
	return e, nil
}

func (e *nativeEngine) store(ctx context.Context, data []byte) (uint64, error) {
	p, err := e.module.ExportedFunction("malloc").Call(ctx, uint64(len(data)))
	if err != nil {
		return 0, err
	}
	if p[0] == 0 || !e.module.Memory().Write(uint32(p[0]), data) {
		return 0, errors.New("OCR memory limit exceeded")
	}
	return p[0], nil
}

func (e *nativeEngine) free(ctx context.Context, ptr uint64) {
	_, _ = e.module.ExportedFunction("free").Call(ctx, ptr)
}

func (e *nativeEngine) Recognize(ctx context.Context, data []byte, w, h, dpi int) (string, error) {
	ptr, err := e.store(ctx, data)
	if err != nil {
		return "", err
	}
	defer e.free(ctx, ptr)
	result, err := e.module.ExportedFunction("ocr_recognize").Call(ctx, ptr, uint64(w), uint64(h), uint64(dpi))
	if err != nil {
		return "", err
	}
	if result[0] == 0 {
		return "", errors.New("OCR could not recognize the page")
	}
	n, err := e.module.ExportedFunction("ocr_result_size").Call(ctx)
	if err != nil {
		return "", err
	}
	if n[0] > 16<<20 {
		return "", errors.New("OCR page result is too large")
	}
	data, ok := e.module.Memory().Read(uint32(result[0]), uint32(n[0]))
	if !ok {
		return "", errors.New("invalid OCR result memory")
	}
	return string(data), nil
}

func (e *nativeEngine) Close() { _ = e.runtime.Close(context.WithoutCancel(e.ctx)) }
