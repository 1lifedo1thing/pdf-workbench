// Package preview renders PDF page images independently of export.
package preview

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"

	"pdfworkbench/internal/document/failure"
)

type Document struct {
	pool  pdfium.Pool
	pdf   pdfium.Pdfium
	ref   references.FPDF_DOCUMENT
	Pages int
}

// Open creates a renderer for one source. Calls to the returned document
// must be serialized. The caller must keep the reader open until Document.Close.
func Open(ctx context.Context, src io.ReadSeeker, size int64) (*Document, error) {
	return open(ctx, src, size, nil, webassembly.Init)
}

// OpenWithModule uses a separately packaged PDFium module.
func OpenWithModule(ctx context.Context, src io.ReadSeeker, size int64, module []byte) (*Document, error) {
	return open(ctx, src, size, module, webassembly.InitWithWASM)
}

func open(ctx context.Context, src io.ReadSeeker, size int64, module []byte, initPool func(webassembly.Config) (pdfium.Pool, error)) (*Document, error) {
	if size <= 0 {
		return nil, failure.InvalidPDF
	}
	// Thumbnails use the interpreter on every target, including platforms
	// where the app cannot allocate executable memory.
	config := wazero.NewRuntimeConfigInterpreter().
		WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
		WithMemoryLimitPages(4096).
		WithCloseOnContextDone(true)
	pool, err := initPool(webassembly.Config{
		Context: ctx, MaxTotal: 1, RuntimeConfig: config, FSConfig: wazero.NewFSConfig(),
		Stdout: io.Discard, Stderr: io.Discard, WASM: module,
	})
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
