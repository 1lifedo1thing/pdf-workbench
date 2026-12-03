// Package conversion imports local document formats into PDF.
package conversion

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"path"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/signintech/gopdf"
	"golang.org/x/text/encoding/simplifiedchinese"
	textunicode "golang.org/x/text/encoding/unicode"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

const (
	maxInput    = 64 << 20
	maxExpanded = 128 << 20
	maxText     = 4 << 20
)

type Converter struct {
	font     []byte
	loadFont func() (*gopdf.FontContainer, error)
}

// New prepares a converter that can reuse the parsed font across conversions.
// The font bytes must remain immutable while the converter is in use.
func New(font []byte) *Converter {
	return &Converter{
		font: font,
		loadFont: sync.OnceValues(func() (*gopdf.FontContainer, error) {
			container := new(gopdf.FontContainer)
			if err := container.AddTTFFontData("workbench", font); err != nil {
				return nil, fmt.Errorf("load application font: %w", err)
			}
			return container, nil
		}),
	}
}

func (c *Converter) Generate(ctx context.Context, task request.Task, dst io.Writer) (request.Result, error) {
	result := request.Result{Format: task.Tool.Format()}
	expected, ok := task.Tool.Conversion()
	if !ok || len(task.Inputs) != 1 || task.Inputs[0] == nil || dst == nil {
		return result, failure.InvalidOptions
	}
	var options request.Conversion
	if task.Conversion != nil {
		options = *task.Conversion
	}
	src := task.Inputs[0]
	length, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return result, fmt.Errorf("%w: %w", failure.ReadInput, err)
	}
	if length < 0 {
		return result, failure.ReadInput
	}
	if length > maxInput {
		return result, failure.DocumentTooLarge
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return result, fmt.Errorf("%w: %w", failure.ReadInput, err)
	}
	reader, ok := src.(io.ReaderAt)
	if !ok {
		data, err := io.ReadAll(io.LimitReader(contextReader{ctx, src}, length))
		if err != nil {
			return result, fmt.Errorf("%w: %w", failure.ReadInput, err)
		}
		reader = bytes.NewReader(data)
	}
	kind, archive, data, err := identify(ctx, reader, length, expected, options.Name)
	if err != nil {
		return result, err
	}
	if expected != "" && kind != expected {
		return result, failure.UnsupportedFormat
	}
	if options.Sheet != "" && kind != request.XLSX {
		return result, failure.InvalidOptions
	}
	warnings := make(map[request.ConversionWarning]bool)
	switch kind {
	case request.DOCX:
		err = renderDOCX(ctx, reader, length, archive, dst, c.font, task.Progress, warnings)
	case request.XLSX:
		err = c.renderXLSX(ctx, reader, length, archive, options.Sheet, dst, task.Progress, warnings)
	case request.PPTX:
		err = c.renderPPTX(ctx, reader, length, archive, dst, task.Progress, warnings)
	case request.ODT, request.ODS, request.ODP, request.ODG:
		err = c.renderODF(ctx, kind, io.NewSectionReader(reader, 0, length), dst, warnings)
	default:
		err = c.renderText(ctx, kind, archive, data, dst, warnings)
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if err != nil {
		var code failure.Code
		if !errors.As(err, &code) {
			err = fmt.Errorf("%w: %w", failure.InvalidDocument, err)
		}
		return result, err
	}
	for _, code := range []request.ConversionWarning{request.LayoutChanged, request.MissingFormulaResult, request.ExternalImages, request.MissingGlyphs} {
		if warnings[code] {
			result.Warnings = append(result.Warnings, code)
		}
	}
	return result, nil
}

type contextReader struct {
	ctx context.Context
	io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func identify(ctx context.Context, src io.ReaderAt, size int64, expected request.DocumentKind, name string) (request.DocumentKind, map[string]*zip.File, []byte, error) {
	head := make([]byte, min(size, 8))
	if _, err := io.ReadFull(io.NewSectionReader(src, 0, size), head); err != nil {
		return "", nil, nil, failure.ReadInput
	}
	if bytes.HasPrefix(head, []byte("PK\x03\x04")) || bytes.HasPrefix(head, []byte("PK\x05\x06")) {
		archive, err := checkedArchive(src, size)
		if err != nil {
			return "", nil, nil, err
		}
		switch {
		case archive["[Content_Types].xml"] != nil && archive["word/document.xml"] != nil:
			return request.DOCX, archive, nil, nil
		case archive["[Content_Types].xml"] != nil && archive["xl/workbook.xml"] != nil:
			return request.XLSX, archive, nil, nil
		case archive["[Content_Types].xml"] != nil && archive["ppt/presentation.xml"] != nil:
			return request.PPTX, archive, nil, nil
		case archive["mimetype"] != nil:
			mime, err := readFile(ctx, archive["mimetype"], 128)
			if err != nil {
				return "", nil, nil, err
			}
			if string(mime) == "application/epub+zip" && archive["META-INF/container.xml"] != nil {
				return request.EPUB, archive, nil, nil
			}
			if archive["content.xml"] != nil {
				switch string(mime) {
				case "application/vnd.oasis.opendocument.text":
					return request.ODT, archive, nil, nil
				case "application/vnd.oasis.opendocument.spreadsheet":
					return request.ODS, archive, nil, nil
				case "application/vnd.oasis.opendocument.presentation":
					return request.ODP, archive, nil, nil
				case "application/vnd.oasis.opendocument.graphics":
					return request.ODG, archive, nil, nil
				}
			}
		}
		if archive["index.html"] != nil {
			return request.HTML, archive, nil, nil
		}
		return "", nil, nil, failure.UnsupportedFormat
	}
	if bytes.HasPrefix(head, []byte("%PDF-")) || bytes.HasPrefix(head, []byte("%!PS")) ||
		bytes.HasPrefix(head, []byte{0xd0, 0xcf, 0x11, 0xe0}) {
		return "", nil, nil, failure.UnsupportedFormat
	}
	if size > maxText {
		return "", nil, nil, failure.DocumentTooLarge
	}
	data, err := io.ReadAll(contextReader{ctx, io.NewSectionReader(src, 0, size)})
	if err != nil {
		return "", nil, nil, err
	}
	if expected == request.TXT || expected == request.Markdown {
		text, err := decodeText(data, expected == request.TXT)
		return expected, nil, text, err
	}
	if looksLikeMail(data) {
		return request.EML, nil, data, nil
	}
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("{\\rtf")) {
		return request.RTF, nil, data, nil
	}
	data, err = decodeText(data, strings.EqualFold(path.Ext(name), ".txt"))
	if err != nil {
		return "", nil, nil, err
	}
	prefix := strings.ToLower(strings.TrimSpace(string(data[:min(len(data), 1024)])))
	for _, tag := range []string{"<!doctype html", "<html", "<head", "<body"} {
		if strings.HasPrefix(prefix, tag) {
			return request.HTML, nil, data, nil
		}
	}
	switch {
	case expected == request.HTML && strings.HasPrefix(prefix, "<"):
		return request.HTML, nil, data, nil
	case strings.EqualFold(path.Ext(name), ".md") || strings.EqualFold(path.Ext(name), ".markdown"):
		return request.Markdown, nil, data, nil
	default:
		return request.TXT, nil, data, nil
	}
}

func checkedArchive(src io.ReaderAt, size int64) (map[string]*zip.File, error) {
	archive, err := zip.NewReader(src, size)
	if err != nil {
		return nil, failure.InvalidDocument
	}
	if len(archive.File) > 4096 {
		return nil, failure.DocumentTooLarge
	}
	files := make(map[string]*zip.File, len(archive.File))
	var total uint64
	for _, file := range archive.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if !filepathInArchive(file.Name) || files[file.Name] != nil {
			return nil, failure.InvalidDocument
		}
		if file.UncompressedSize64 > maxExpanded-total {
			return nil, failure.DocumentTooLarge
		}
		total += file.UncompressedSize64
		files[file.Name] = file
	}
	return files, nil
}

func filepathInArchive(name string) bool {
	return name != "." && !path.IsAbs(name) && path.Clean(name) == name &&
		name != ".." && !strings.HasPrefix(name, "../") && !strings.Contains(name, "\\")
}

func readFile(ctx context.Context, file *zip.File, limit int64) ([]byte, error) {
	if file == nil {
		return nil, failure.InvalidDocument
	}
	if file.UncompressedSize64 > uint64(limit) {
		return nil, failure.DocumentTooLarge
	}
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(contextReader{ctx, reader}, limit+1))
	if int64(len(data)) > limit {
		return nil, failure.DocumentTooLarge
	}
	return data, err
}

func decodeText(data []byte, legacy bool) ([]byte, error) {
	var err error
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		data, err = textunicode.UTF16(textunicode.LittleEndian, textunicode.ExpectBOM).NewDecoder().Bytes(data)
	case utf8.Valid(data):
		data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	case legacy:
		data, err = simplifiedchinese.GB18030.NewDecoder().Bytes(data)
	default:
		return nil, failure.UnsupportedFormat
	}
	if err != nil || bytes.ContainsRune(data, utf8.RuneError) ||
		bytes.ContainsFunc(data, func(r rune) bool { return r != '\n' && r != '\r' && r != '\t' && r != '\f' && unicode.IsControl(r) }) {
		return nil, failure.InvalidDocument
	}
	return data, nil
}

func looksLikeMail(data []byte) bool {
	// A header block with standard message fields distinguishes mail from plain text.
	if len(data) == 0 || len(data) > maxText {
		return false
	}
	header, _, ok := strings.Cut(string(data), "\n\n")
	if !ok {
		header, _, ok = strings.Cut(string(data), "\r\n\r\n")
	}
	if !ok || len(header) > 64<<10 {
		return false
	}
	found := make(map[string]bool)
	for line := range strings.SplitSeq(header, "\n") {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		key, _, ok := strings.Cut(line, ":")
		if !ok {
			return false
		}
		found[textproto.CanonicalMIMEHeaderKey(key)] = true
	}
	return (found["From"] || found["To"] || found["Date"]) &&
		(found["Subject"] || found["MIME-Version"] || found["Message-Id"])
}
