//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"errors"
	"syscall/js"
)

const searchIndexDB = "pdf-workbench-search-index"
const searchIndexStore = "documents"

func openSearchIndexDB() (js.Value, error) {
	idb := js.Global().Get("indexedDB")
	if idb.IsUndefined() || idb.IsNull() {
		return js.Undefined(), errors.New("browser storage is unavailable")
	}
	request := idb.Call("open", searchIndexDB, 1)
	done := make(chan js.Value, 1)
	var openErr error
	upgrade := js.FuncOf(func(_ js.Value, args []js.Value) any {
		db := args[0].Get("target").Get("result")
		stores := db.Get("objectStoreNames")
		if !stores.Call("contains", searchIndexStore).Bool() {
			options := js.Global().Get("Object").New()
			options.Set("keyPath", "hash")
			db.Call("createObjectStore", searchIndexStore, options)
		}
		return nil
	})
	success := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- args[0].Get("target").Get("result")
		return nil
	})
	failure := js.FuncOf(func(_ js.Value, args []js.Value) any {
		openErr = jsErrorMessage(args[0].Get("target").Get("error"))
		done <- js.Undefined()
		return nil
	})
	request.Set("onupgradeneeded", upgrade)
	request.Set("onsuccess", success)
	request.Set("onerror", failure)
	db := <-done
	request.Set("onupgradeneeded", js.Null())
	request.Set("onsuccess", js.Null())
	request.Set("onerror", js.Null())
	upgrade.Release()
	success.Release()
	failure.Release()
	if openErr != nil {
		return js.Undefined(), openErr
	}
	return db, nil
}

func jsErrorMessage(value js.Value) error {
	if value.IsUndefined() || value.IsNull() {
		return errors.New("browser storage request failed")
	}
	message := value.Get("message")
	if message.Type() == js.TypeString && message.String() != "" {
		return errors.New(message.String())
	}
	return errors.New("browser storage request failed")
}

func searchIndexRequest(request js.Value, read func(js.Value) error) error {
	done := make(chan error, 1)
	// Run read inside the success event so writes can use the active transaction.
	success := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- read(args[0].Get("target").Get("result"))
		return nil
	})
	failure := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- jsErrorMessage(args[0].Get("target").Get("error"))
		return nil
	})
	request.Set("onsuccess", success)
	request.Set("onerror", failure)
	err := <-done
	request.Set("onsuccess", js.Null())
	request.Set("onerror", js.Null())
	success.Release()
	failure.Release()
	return err
}

func searchIndexTransaction(ctx context.Context, mode string, action func(js.Value) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db, err := openSearchIndexDB()
	if err != nil {
		return err
	}
	defer db.Call("close")
	if err := ctx.Err(); err != nil {
		return err
	}
	tx := db.Call("transaction", searchIndexStore, mode)
	completed := make(chan error, 1)
	complete := js.FuncOf(func(js.Value, []js.Value) any { completed <- nil; return nil })
	failure := js.FuncOf(func(_ js.Value, args []js.Value) any {
		completed <- jsErrorMessage(args[0].Get("target").Get("error"))
		return nil
	})
	tx.Set("oncomplete", complete)
	tx.Set("onabort", failure)
	actionErr := action(tx.Call("objectStore", searchIndexStore))
	if actionErr != nil {
		func() {
			defer func() { _ = recover() }()
			tx.Call("abort")
		}()
	}
	txErr := <-completed
	tx.Set("oncomplete", js.Null())
	tx.Set("onabort", js.Null())
	complete.Release()
	failure.Release()
	if actionErr != nil {
		return actionErr
	}
	return txErr
}

func browserSearchIndex(result js.Value) (searchIndexSnapshot, error) {
	var docs []storedSearchPDF
	for i := 0; i < result.Length(); i++ {
		encoded := js.Global().Get("JSON").Call("stringify", result.Index(i))
		var doc storedSearchPDF
		if err := json.Unmarshal([]byte(encoded.String()), &doc); err != nil {
			return searchIndexSnapshot{}, err
		}
		docs = append(docs, doc)
	}
	snapshot := searchIndexSnapshotOf(docs)
	if searchIndexBytes(snapshot.docs) > maxSearchIndexBytes {
		return searchIndexSnapshot{}, errSearchIndexFull
	}
	return snapshot, nil
}

func readSearchIndex(ctx context.Context, _ string) (searchIndexSnapshot, error) {
	var snapshot searchIndexSnapshot
	err := searchIndexTransaction(ctx, "readonly", func(store js.Value) error {
		return searchIndexRequest(store.Call("getAll"), func(result js.Value) error {
			var err error
			snapshot, err = browserSearchIndex(result)
			return err
		})
	})
	return snapshot, err
}

func putBrowserSearchPDF(store js.Value, doc storedSearchPDF) error {
	encoded, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	store.Call("put", js.Global().Get("JSON").Call("parse", string(encoded)))
	return nil
}

func writeSearchIndex(ctx context.Context, _, generation string, changes map[string]storedSearchPDF) error {
	return searchIndexTransaction(ctx, "readwrite", func(store js.Value) error {
		return searchIndexRequest(store.Call("getAll"), func(result js.Value) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			snapshot, err := browserSearchIndex(result)
			if err != nil {
				return err
			}
			if _, err := snapshot.withChanges(generation, changes); err != nil {
				return err
			}
			for _, doc := range changes {
				if err := putBrowserSearchPDF(store, doc); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

func clearSearchIndex(ctx context.Context, _ string) error {
	marker := searchIndexClearMarker()
	return searchIndexTransaction(ctx, "readwrite", func(store js.Value) error {
		store.Call("clear")
		return putBrowserSearchPDF(store, marker)
	})
}
