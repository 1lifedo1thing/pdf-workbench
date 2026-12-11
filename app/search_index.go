package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode"

	"github.com/nsgo-dev/nsgo/core"
)

const maxSearchIndexBytes = 64 << 20
const searchTextVersion = 1
const searchIndexGenerationKey = "!generation"

var (
	errSearchIndexFull    = errors.New("local search index is full")
	errSearchIndexCleared = errors.New("local search index was cleared")
)

type storedSearchPDF struct {
	Hash    string   `json:"hash"`
	Name    string   `json:"name"`
	Pages   []string `json:"pages"`
	Version int      `json:"version,omitempty"`
}

type searchIndexSnapshot struct {
	generation string
	docs       []storedSearchPDF
}

func searchIndexSnapshotOf(entries []storedSearchPDF) searchIndexSnapshot {
	var snapshot searchIndexSnapshot
	for _, entry := range entries {
		if entry.Hash == searchIndexGenerationKey {
			snapshot.generation = entry.Name
		} else if entry.Hash != "" && len(entry.Pages) > 0 {
			snapshot.docs = append(snapshot.docs, entry)
		}
	}
	return snapshot
}

func searchIndexClearMarker() storedSearchPDF {
	return storedSearchPDF{Hash: searchIndexGenerationKey, Name: rand.Text()}
}

func (s searchIndexSnapshot) withChanges(generation string, changes map[string]storedSearchPDF) ([]storedSearchPDF, error) {
	if s.generation != generation {
		return nil, errSearchIndexCleared
	}
	docs := make([]storedSearchPDF, 0, len(s.docs)+len(changes))
	for _, doc := range s.docs {
		if _, updated := changes[doc.Hash]; !updated {
			docs = append(docs, doc)
		}
	}
	for _, doc := range changes {
		docs = append(docs, doc)
	}
	if searchIndexBytes(docs) > maxSearchIndexBytes {
		return nil, errSearchIndexFull
	}
	return docs, nil
}

type indexedSearchPDF struct {
	storedSearchPDF
	File    core.File
	HasFile bool
}

var (
	cjkLineBreak     = regexp.MustCompile(`([\p{Han}])\s+([\p{Han}])`)
	latinHyphenBreak = regexp.MustCompile(`([A-Za-z])-\s*\n\s*([a-z])`)
)

func searchFileHash(ctx context.Context, file core.File) (string, error) {
	src, err := file.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()
	h := sha256.New()
	buffer := make([]byte, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, readErr := src.Read(buffer)
		if n > 0 {
			_, _ = h.Write(buffer[:n])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func normalizeSearchText(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	text = strings.ReplaceAll(text, "\x00", "")
	text = latinHyphenBreak.ReplaceAllString(text, "$1$2")
	for {
		next := cjkLineBreak.ReplaceAllString(text, "$1$2")
		if next == text {
			break
		}
		text = next
	}
	return strings.Join(strings.Fields(text), " ")
}

type parsedSearchQuery struct {
	include []string
	exclude []string
}

func parseSearchQuery(text string) parsedSearchQuery {
	var query parsedSearchQuery
	runes := []rune(text)
	for i := 0; i < len(runes); {
		for i < len(runes) && unicode.IsSpace(runes[i]) {
			i++
		}
		if i == len(runes) {
			break
		}
		negative := runes[i] == '-'
		if negative {
			i++
		}
		var token strings.Builder
		if i < len(runes) && runes[i] == '"' {
			i++
			for i < len(runes) && runes[i] != '"' {
				token.WriteRune(runes[i])
				i++
			}
			if i < len(runes) {
				i++
			}
		} else {
			for i < len(runes) && !unicode.IsSpace(runes[i]) {
				token.WriteRune(runes[i])
				i++
			}
		}
		term := strings.Map(unicode.ToLower, normalizeSearchText(token.String()))
		if term == "" {
			continue
		}
		if negative {
			query.exclude = append(query.exclude, term)
		} else {
			query.include = append(query.include, term)
		}
	}
	return query
}

func searchIndexBytes(docs []storedSearchPDF) int {
	total := 0
	for _, doc := range docs {
		total += len(doc.Name)
		for _, page := range doc.Pages {
			total += len(page)
		}
	}
	return total
}
