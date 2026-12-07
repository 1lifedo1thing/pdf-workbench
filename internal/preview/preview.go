// Package preview renders PDF page images independently of export.
package preview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/wasmengine"
)

type Document struct {
	pool  pdfium.Pool
	pdf   pdfium.Pdfium
	ref   references.FPDF_DOCUMENT
	Pages int
}

// Zero-value initialization lets Go omit the embedded PDFium module from Web builds.
// The browser workers open the separately fetched module with OpenWithModule.
var embedded struct {
	configOnce sync.Once
	config     wazero.RuntimeConfig
	warmUpOnce sync.Once
	warmUpDone <-chan struct{}
}

func embeddedConfig() wazero.RuntimeConfig {
	embedded.configOnce.Do(func() {
		embedded.config = rendererConfig(wasmengine.CachedConfig(wazero.NewRuntimeConfigInterpreter()))
	})
	return embedded.config
}

func precompiled() <-chan struct{} {
	embedded.warmUpOnce.Do(func() {
		done := make(chan struct{})
		embedded.warmUpDone = done
		go func() {
			defer close(done)
			pool, err := webassembly.Init(poolConfig(context.Background(), embeddedConfig(), nil))
			if err == nil {
				pool.Close()
			}
		}()
	})
	return embedded.warmUpDone
}

// WarmUp starts compiling the embedded renderer while the Android UI opens.
func WarmUp() { precompiled() }

// Open creates a renderer for one source. Calls to the returned document
// must be serialized. The caller must keep the reader open until Document.Close.
func Open(ctx context.Context, src io.ReadSeeker, size int64) (*Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if size <= 0 {
		return nil, failure.InvalidPDF
	}
	if runtime.GOOS == "android" {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-precompiled():
		}
	}
	return open(ctx, src, size, poolConfig(ctx, embeddedConfig(), nil), webassembly.Init)
}

// OpenWithModule uses a separately packaged PDFium module.
func OpenWithModule(ctx context.Context, src io.ReadSeeker, size int64, module []byte) (*Document, error) {
	config := rendererConfig(wazero.NewRuntimeConfigInterpreter())
	return open(ctx, src, size, poolConfig(ctx, config, module), webassembly.InitWithWASM)
}

func rendererConfig(config wazero.RuntimeConfig) wazero.RuntimeConfig {
	return config.WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
		WithMemoryLimitPages(4096).
		WithCloseOnContextDone(true)
}

func poolConfig(ctx context.Context, config wazero.RuntimeConfig, module []byte) webassembly.Config {
	return webassembly.Config{
		Context: wasmengine.CompilationContext(ctx), MaxTotal: 1, RuntimeConfig: config, FSConfig: wazero.NewFSConfig(),
		Stdout: io.Discard, Stderr: io.Discard, WASM: module,
	}
}

func open(ctx context.Context, src io.ReadSeeker, size int64, config webassembly.Config, initPool func(webassembly.Config) (pdfium.Pool, error)) (*Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if size <= 0 {
		return nil, failure.InvalidPDF
	}
	pool, err := initPool(config)
	if err != nil {
		return nil, err
	}
	d := &Document{pool: pool}
	ok := false
	defer func() {
		if !ok {
			d.Close()
		}
	}()
	d.pdf, err = pool.GetInstanceWithContext(ctx)
	if err != nil {
		return nil, err
	}
	opened, err := d.pdf.OpenDocument(&requests.OpenDocument{FileReader: src, FileReaderSize: size})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", failure.InvalidPDF, err)
	}
	d.ref = opened.Document
	security, err := d.pdf.FPDF_GetSecurityHandlerRevision(&requests.FPDF_GetSecurityHandlerRevision{Document: d.ref})
	if err != nil || security.SecurityHandlerRevision != -1 {
		return nil, failure.InvalidPDF
	}
	count, err := d.pdf.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: d.ref})
	if err != nil || count.PageCount < 1 {
		return nil, failure.InvalidPDF
	}
	d.Pages = count.PageCount
	ok = true
	return d, nil
}

func (d *Document) PageCount() int { return d.Pages }

func (d *Document) Close() {
	if d.pdf != nil {
		d.pdf.Close()
	}
	d.pool.Close()
}

func (d *Document) renderRequest(page, side int) (*requests.RenderPageInPixels, error) {
	if page < 1 || page > d.Pages {
		return nil, errors.New("page out of range")
	}
	side = min(max(1, side), 1280)
	return &requests.RenderPageInPixels{
		Page:  requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: page - 1}},
		Width: side, Height: side,
		RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT,
		RenderForm:  true,
	}, nil
}
