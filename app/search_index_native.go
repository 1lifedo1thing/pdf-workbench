//go:build !js || !wasm

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

var searchIndexMu sync.Mutex

func searchIndexPath(dataDir string) string {
	return filepath.Join(dataDir, "search-index.json")
}

func readSearchIndex(ctx context.Context, dataDir string) (searchIndexSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return searchIndexSnapshot{}, err
	}
	searchIndexMu.Lock()
	defer searchIndexMu.Unlock()
	return loadSearchIndexFile(dataDir)
}

func loadSearchIndexFile(dataDir string) (searchIndexSnapshot, error) {
	if dataDir == "" {
		return searchIndexSnapshot{}, nil
	}
	data, err := os.ReadFile(searchIndexPath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return searchIndexSnapshot{}, nil
	}
	if err != nil {
		return searchIndexSnapshot{}, err
	}
	if len(data) > maxSearchIndexBytes {
		return searchIndexSnapshot{}, errSearchIndexFull
	}
	var docs []storedSearchPDF
	if err := json.Unmarshal(data, &docs); err != nil {
		return searchIndexSnapshot{}, err
	}
	return searchIndexSnapshotOf(docs), nil
}

func writeSearchIndex(ctx context.Context, dataDir, generation string, changes map[string]storedSearchPDF) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	searchIndexMu.Lock()
	defer searchIndexMu.Unlock()
	current, err := loadSearchIndexFile(dataDir)
	if err != nil {
		return err
	}
	docs, err := current.withChanges(generation, changes)
	if err != nil {
		return err
	}
	if generation != "" {
		docs = append(docs, storedSearchPDF{Hash: searchIndexGenerationKey, Name: generation})
	}
	return saveSearchIndexFile(ctx, dataDir, docs)
}

func saveSearchIndexFile(ctx context.Context, dataDir string, docs []storedSearchPDF) error {
	if dataDir == "" {
		return errors.New("application data directory is unavailable")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(docs)
	if err != nil {
		return err
	}
	if len(data) > maxSearchIndexBytes {
		return errSearchIndexFull
	}
	tmp, err := os.CreateTemp(dataDir, "search-index-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(name, searchIndexPath(dataDir))
}

func clearSearchIndex(ctx context.Context, dataDir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	searchIndexMu.Lock()
	defer searchIndexMu.Unlock()
	if err := saveSearchIndexFile(ctx, dataDir, []storedSearchPDF{searchIndexClearMarker()}); err != nil {
		return err
	}
	err := os.Remove(searchIndexPath(dataDir) + ".backup")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
