package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func (e *editor) loadSearchLibrary(files []core.File) {
	if e.analysisCancel != nil {
		e.analysisCancel()
	}
	ctx, cancel := context.WithCancel(e.lifetime)
	e.analysisCancel = cancel
	e.analysis.Set(analysisData{loading: true})
	go func() {
		result, err := e.indexSearchFiles(ctx, files)
		if err != nil {
			result.err = failureMessage(err)
		}
		if ctx.Err() == nil {
			e.cx.Post(func() {
				if ctx.Err() == nil {
					e.analysis.Set(result)
				}
				cancel()
			})
		} else {
			cancel()
		}
	}()
}

func (e *editor) indexSearchFiles(ctx context.Context, files []core.File) (analysisData, error) {
	snapshot, err := readSearchIndex(ctx, e.cx.DataDir())
	var notice message
	if err != nil {
		notice = locales.SearchIndexSaveFailed
	}
	byHash := make(map[string]storedSearchPDF, len(snapshot.docs)+len(files))
	loaded := make(map[string]core.File, len(files))
	for _, doc := range snapshot.docs {
		byHash[doc.Hash] = doc
	}
	changes := make(map[string]storedSearchPDF)
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return analysisData{}, err
		}
		hash, err := searchFileHash(ctx, file)
		if err != nil {
			notice = locales.SearchSomeFilesFailed
			continue
		}
		loaded[hash] = file
		if doc, ok := byHash[hash]; ok && doc.Version == searchTextVersion {
			if doc.Name != file.Name {
				doc.Name = file.Name
				byHash[hash], changes[hash] = doc, doc
			}
			continue
		}
		out, err := generate(ctx, ctx, e.cache, []core.File{file}, request.Task{Tool: request.SearchPDF})
		if err != nil {
			notice = locales.SearchSomeFilesFailed
			continue
		}
		if out == nil {
			notice = locales.SearchSomeFilesFailed
			continue
		}
		var pages []string
		err = json.Unmarshal(out.save.Data, &pages)
		out.discard()
		if err != nil || len(pages) == 0 {
			notice = locales.SearchSomeFilesFailed
			continue
		}
		for i := range pages {
			pages[i] = normalizeSearchText(pages[i])
		}
		doc := storedSearchPDF{Hash: hash, Name: file.Name, Pages: pages, Version: searchTextVersion}
		byHash[hash], changes[hash] = doc, doc
	}

	if len(changes) > 0 && err == nil {
		switch err := writeSearchIndex(ctx, e.cx.DataDir(), snapshot.generation, changes); {
		case errors.Is(err, errSearchIndexCleared):
			// A clear in another tab invalidated the files already read by this job.
			return analysisData{}, nil
		case errors.Is(err, errSearchIndexFull):
			notice = locales.SearchIndexFull
		case err != nil && ctx.Err() == nil:
			notice = locales.SearchIndexSaveFailed
		}
	}
	all := make([]storedSearchPDF, 0, len(byHash))
	for _, doc := range byHash {
		all = append(all, doc)
	}
	slices.SortFunc(all, func(a, b storedSearchPDF) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return strings.Compare(a.Hash, b.Hash)
	})
	docs := make([]indexedSearchPDF, 0, len(all))
	for _, doc := range all {
		indexed := indexedSearchPDF{storedSearchPDF: doc}
		if file, ok := loaded[doc.Hash]; ok {
			indexed.File, indexed.HasFile = file, true
		}
		docs = append(docs, indexed)
	}
	if len(files) > 0 && len(docs) == 0 {
		return analysisData{notice: notice}, failure.NoText
	}
	return analysisData{search: docs, notice: notice}, nil
}

func (e *editor) clearIndexedSearch() {
	if e.active.GetUntracked() != idle {
		return
	}
	if e.analysisCancel != nil {
		e.analysisCancel()
		e.analysisCancel = nil
	}
	ctx, cancel := context.WithCancel(e.lifetime)
	defer cancel()
	if err := clearSearchIndex(ctx, e.cx.DataDir()); err != nil {
		e.fileStatus.Set(locales.SearchIndexSaveFailed)
		return
	}
	if p := e.preview.GetUntracked(); p != nil {
		p.stop()
	}
	e.preview.Set(nil)
	e.analysis.Set(analysisData{})
	e.current.Set(0)
	e.fileStatus.Set(nil)
	files := e.files.GetUntracked()
	e.files.Set(nil)
	release(files)
}
