//go:build !js

package preview

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCachedRendererKeepsDocumentsIndependent(t *testing.T) {
	open := func(ctx context.Context, name string) *Document {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", name+".pdf"))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := Open(ctx, bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(doc.Close)
		return doc
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a, b := open(ctx, "A"), open(t.Context(), "B")
	if text, err := a.Text(1); err != nil || text != "Page A" {
		t.Fatalf("first document text = %q, %v", text, err)
	}
	cancel()
	if _, err := a.Render(1, 192); err == nil {
		t.Fatal("rendering the canceled document succeeded")
	}
	if text, err := b.Text(1); err != nil || text != "Page B" {
		t.Fatalf("second document text = %q, %v", text, err)
	}
}
