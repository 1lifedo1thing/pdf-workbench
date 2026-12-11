//go:build !js || !wasm

package main

import (
	"errors"
	"slices"
	"testing"
)

func TestSearchIndexConcurrentUpdatesAndClear(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	stale, err := readSearchIndex(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	write := func(generation, hash string) error {
		doc := storedSearchPDF{Hash: hash, Name: hash + ".pdf", Pages: []string{"Indexed text"}}
		return writeSearchIndex(ctx, dir, generation, map[string]storedSearchPDF{hash: doc})
	}
	for _, doc := range []string{"first", "second"} {
		if err := write(stale.generation, doc); err != nil {
			t.Fatal(err)
		}
	}
	merged, err := readSearchIndex(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	var hashes []string
	for _, doc := range merged.docs {
		hashes = append(hashes, doc.Hash)
	}
	slices.Sort(hashes)
	if !slices.Equal(hashes, []string{"first", "second"}) {
		t.Fatalf("stored hashes = %v", hashes)
	}
	if err := clearSearchIndex(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if err := write(merged.generation, "third"); !errors.Is(err, errSearchIndexCleared) {
		t.Fatalf("write from cleared index = %v", err)
	}
	cleared, err := readSearchIndex(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared.docs) != 0 || cleared.generation == merged.generation {
		t.Fatalf("cleared index = %+v", cleared)
	}
	if err := write(cleared.generation, "third"); err != nil {
		t.Fatal(err)
	}
}
