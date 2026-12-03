//go:build !js

package document

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/xuri/excelize/v2"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func zipFixture(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for name, data := range files {
		part, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func importDocument(t *testing.T, tool request.Tool, filename, sheet string, input []byte) ([]byte, request.Result, error) {
	t.Helper()
	var out bytes.Buffer
	result, err := Generate(t.Context(), request.Task{
		Tool: tool, Conversion: &request.Conversion{Name: filename, Sheet: sheet},
		Inputs: []io.ReadSeeker{bytes.NewReader(input)},
	}, &out, nil, nil)
	return out.Bytes(), result, err
}

func checkConvertedPDF(t *testing.T, data []byte, pages int, lines ...string) {
	t.Helper()
	count, err := api.PageCount(t.Context(), bytes.NewReader(data), nil)
	if err != nil || count != pages {
		t.Fatalf("PDF page count = %d, want %d: %v", count, pages, err)
	}
	var text bytes.Buffer
	_, err = Generate(t.Context(), request.Task{Tool: request.PDFToText, Inputs: []io.ReadSeeker{bytes.NewReader(data)}}, &text, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	remainder := text.String()
	for _, line := range lines {
		_, rest, ok := strings.Cut(remainder, line)
		if !ok {
			t.Fatalf("expected %q in order in %q", line, text.String())
		}
		remainder = rest
	}
}

func TestConvertDocumentFormats(t *testing.T) {
	docx := zipFixture(t, map[string]string{
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"word/document.xml": `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
			<w:p><w:r><w:t>Chinese 中文段落</w:t></w:r></w:p>
			<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Table cell</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
			<w:p><w:r><w:br w:type="page"/><w:t>Second page</w:t></w:r></w:p>
		</w:body></w:document>`,
	})
	book := excelize.NewFile()
	if _, err := book.NewSheet("数据"); err != nil {
		t.Fatal(err)
	}
	for cell, value := range map[string]string{"A1": "Excluded", "B2": "合并单元格", "B4": "Final row"} {
		if err := book.SetCellStr("数据", cell, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := book.SetColWidth("数据", "C", "C", 25); err != nil {
		t.Fatal(err)
	}
	if err := book.MergeCell("数据", "B2", "C2"); err != nil {
		t.Fatal(err)
	}
	if err := book.SetDefinedName(&excelize.DefinedName{Name: "_xlnm.Print_Area", RefersTo: "'数据'!$B$2:$C$4", Scope: "数据"}); err != nil {
		t.Fatal(err)
	}
	if err := book.SetCellFormula("数据", "C3", "SUM(12,7)"); err != nil {
		t.Fatal(err)
	}
	if err := book.SetCellInt("数据", "B3", 123456); err != nil {
		t.Fatal(err)
	}
	if err := book.SetCellFormula("数据", "B3", "1+1"); err != nil {
		t.Fatal(err)
	}
	xlsx, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if err := book.Close(); err != nil {
		t.Fatal(err)
	}
	epub := zipFixture(t, map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/book.opf"/></rootfiles></container>`,
		"OPS/book.opf":           `<package><manifest><item id="a" href="1.xhtml"/><item id="b" href="2.xhtml"/></manifest><spine><itemref idref="b"/><itemref idref="a"/></spine></package>`,
		"OPS/1.xhtml":            "<html><body>Second chapter</body></html>",
		"OPS/2.xhtml":            "<html><body>First chapter</body></html>",
	})
	odt := zipFixture(t, map[string]string{
		"mimetype": "application/vnd.oasis.opendocument.text",
		"content.xml": `<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0">
			<office:body><office:text><text:h text:outline-level="1">Title</text:h><text:p>ODT 中文</text:p></office:text></office:body></office:document-content>`,
	})
	htmlBundle := zipFixture(t, map[string]string{
		"index.html":    `<!doctype html><html><head><link rel="stylesheet" href="css/print.css"></head><body><p>Intro</p><p class="next">CSS page break</p></body></html>`,
		"css/print.css": ".next { break-before: page; text-align: center; font-size: 20pt }",
	})
	pptx := zipFixture(t, map[string]string{
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
			<Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/></Types>`,
		"ppt/presentation.xml": `<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
			<p:sldIdLst><p:sldId id="256" r:id="rId2"/><p:sldId id="257" r:id="rId1"/></p:sldIdLst><p:sldSz cx="9144000" cy="5143500"/></p:presentation>`,
		"ppt/_rels/presentation.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
			<Relationship Id="rId1" Target="slides/slide1.xml"/><Relationship Id="rId2" Target="slides/slide2.xml"/></Relationships>`,
		"ppt/slides/slide1.xml": `<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
			<p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Second slide</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`,
		"ppt/slides/slide2.xml": `<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
			<p:cSld><p:spTree><p:sp><p:spPr><a:xfrm><a:off x="100000" y="100000"/><a:ext cx="8000000" cy="1200000"/></a:xfrm>
			<a:prstGeom prst="rect"/><a:solidFill><a:srgbClr val="BEDDED"/></a:solidFill></p:spPr>
			<p:txBody><a:p><a:r><a:rPr sz="2500"/><a:t>First slide 中文</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`,
	})
	cases := []struct {
		tool        request.Tool
		name, sheet string
		data        []byte
		pages       int
		lines       []string
		warning     request.ConversionWarning
	}{
		{request.ConvertToPDF, "unrelated.txt", "", docx, 2, []string{"中文段落", "Table cell", "Second page"}, ""},
		{"xlsx-to-pdf", "renamed.bin", "数据", xlsx.Bytes(), 1, []string{"数据", "合并单元格", "123456", "SUM(12,7)", "Final row"}, request.MissingFormulaResult},
		{"txt-to-pdf", "plain", "", []byte("PK office 中文中文\n\fnext page"), 2, []string{"PK office", "中文中文", "next page"}, ""},
		{"txt-to-pdf", "excerpt.txt", "", []byte("From: Alice\nSubject: Project notes\n\nVisible body"), 1, []string{"From: Alice", "Subject: Project notes", "Visible body"}, ""},
		{"markdown-to-pdf", "plain", "", []byte("# Markdown heading\n\n| A | B |\n| --- | --- |\n| 中文 | Row |"), 1, []string{"Markdown heading", "中文", "Row"}, request.LayoutChanged},
		{"webpage-to-pdf", "local.html", "", []byte("<h1>HTML title</h1><div style='break-before: page'>Next page <img src='https://example.invalid/never.png'></div>"), 2, []string{"HTML title", "Next page"}, request.ExternalImages},
		{"rtf-to-pdf", "unknown", "", []byte(`{\rtf1\ansi\ansicpg936\uc1 {\fonttbl{\f0 Never print this;}} First \'d6\'d0\'ce\'c4\page Second \u27979?\u-29739?}`), 2, []string{"First 中文", "Second 测试"}, request.LayoutChanged},
		{"eml-to-pdf", "mail", "", []byte("From: sender@example.invalid\r\nSubject: =?UTF-8?B?5rWL6K+V?=\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nBody 中文"), 1, []string{"测试", "Body 中文"}, ""},
		{"epub-to-pdf", "unknown", "", epub, 2, []string{"First chapter", "Second chapter"}, ""},
		{"odt-to-pdf", "unknown", "", odt, 1, []string{"Title", "ODT 中文"}, request.LayoutChanged},
		{"pptx-to-pdf", "unknown", "", pptx, 2, []string{"First slide 中文", "Second slide"}, request.LayoutChanged},
		{"pdf-converter", "example.zip", "", htmlBundle, 2, []string{"Intro", "CSS page break"}, request.LayoutChanged},
	}
	for _, tc := range cases {
		t.Run(string(tc.tool), func(t *testing.T) {
			out, result, err := importDocument(t, tc.tool, tc.name, tc.sheet, tc.data)
			if err != nil {
				t.Fatal(err)
			}
			if tc.warning != "" && !slices.Contains(result.Warnings, tc.warning) {
				t.Fatalf("warnings = %v, want %q", result.Warnings, tc.warning)
			}
			checkConvertedPDF(t, out, tc.pages, tc.lines...)
		})
	}
}

func TestConvertDocumentMalformed(t *testing.T) {
	for _, item := range []struct {
		tool request.Tool
		data string
		err  error
	}{
		{"docx-to-pdf", "PK\x03\x04 corrupt", failure.InvalidDocument},
		{"xlsx-to-pdf", "not a spreadsheet", failure.UnsupportedFormat},
		{"txt-to-pdf", "\x00\x01\x00", failure.InvalidDocument},
		{"rtf-to-pdf", "{\\rtf1 unfinished", failure.InvalidDocument},
		{"epub-to-pdf", "PK\x03\x04 corrupt", failure.InvalidDocument},
	} {
		out, _, err := importDocument(t, item.tool, "", "", []byte(item.data))
		if len(out) != 0 || !errors.Is(err, item.err) {
			t.Fatalf("%s: got %d output bytes and %v, want %v", item.tool, len(out), err, item.err)
		}
	}
}

func TestConvertHTMLWithLocalImages(t *testing.T) {
	pixels := image.NewRGBA(image.Rect(0, 0, 24, 16))
	for y := range 16 {
		for x := range 24 {
			pixels.SetRGBA(x, y, color.RGBA{R: byte(x * 10), B: byte(y * 16), A: 255})
		}
	}
	for _, tc := range []struct {
		name   string
		encode func(io.Writer, image.Image) error
	}{
		{"photo.jpg", func(dst io.Writer, img image.Image) error { return jpeg.Encode(dst, img, nil) }},
		{"photo.png", png.Encode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var photo bytes.Buffer
			if err := tc.encode(&photo, pixels); err != nil {
				t.Fatal(err)
			}
			source := zipFixture(t, map[string]string{
				"index.html": `<html><body><img src="` + tc.name + `"></body></html>`,
				tc.name:      photo.String(),
			})
			pdf, _, err := importDocument(t, "webpage-to-pdf", "site.zip", "", source)
			if err != nil {
				t.Fatal(err)
			}
			output := runSample(t, pdf, request.Task{Tool: request.EmbeddedImages})
			bundle, err := zip.NewReader(bytes.NewReader(output), int64(len(output)))
			if err != nil || len(bundle.File) != 1 {
				t.Fatalf("expected one embedded image: %v", err)
			}
			data := mustReadArchiveFile(t, bundle, bundle.File[0].Name)
			got, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			want, _, err := image.Decode(bytes.NewReader(photo.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			if got.Bounds() != want.Bounds() {
				t.Fatalf("embedded image bounds = %v, want %v", got.Bounds(), want.Bounds())
			}
			for y := range 16 {
				for x := range 24 {
					if color.RGBAModel.Convert(got.At(x, y)) != color.RGBAModel.Convert(want.At(x, y)) {
						t.Fatalf("embedded pixel (%d, %d) changed", x, y)
					}
				}
			}
		})
	}
}

func TestConcurrentConversionsUseIndependentFontSubsets(t *testing.T) {
	for _, text := range []string{"First 页面甲", "Second 文档乙"} {
		t.Run(text, func(t *testing.T) {
			t.Parallel()
			pdf, _, err := importDocument(t, "txt-to-pdf", "notes.txt", "", []byte(text))
			if err != nil {
				t.Fatal(err)
			}
			extracted := runSample(t, pdf, request.Task{Tool: request.PDFToText})
			if string(extracted) != text {
				t.Fatalf("converted PDF text = %q, want %q", extracted, text)
			}
		})
	}
}

func TestPDFToTIFFAndBack(t *testing.T) {
	pdf, err := os.ReadFile("../../testdata/A.pdf")
	if err != nil {
		t.Fatal(err)
	}
	var tiffOut bytes.Buffer
	result, err := Generate(t.Context(), request.Task{Tool: "pdf-to-tiff",
		Export: &request.ImageExport{DPI: 72}, Inputs: []io.ReadSeeker{bytes.NewReader(pdf)}}, &tiffOut, nil, nil)
	if err != nil || result.Format.MIME != "image/tiff" {
		t.Fatalf("export = %v, %v", result.Format, err)
	}
	_, kind, err := image.DecodeConfig(bytes.NewReader(tiffOut.Bytes()))
	if err != nil || kind != "tiff" {
		t.Fatalf("export image kind = %q, %v", kind, err)
	}
	var out bytes.Buffer
	err = Run(t.Context(), request.Task{Tool: "tiff-to-pdf",
		Import: &request.ImageImport{Paper: "A4", Margin: 10}, Inputs: []io.ReadSeeker{bytes.NewReader(tiffOut.Bytes())}}, &out)
	if err != nil {
		t.Fatal(err)
	}
	count, err := api.PageCount(t.Context(), bytes.NewReader(out.Bytes()), nil)
	if err != nil || count != 1 {
		t.Fatalf("round trip page count = %d, %v", count, err)
	}
}

func TestExportTextDocuments(t *testing.T) {
	input, _, err := importDocument(t, "txt-to-pdf", "sample.txt", "", []byte("First 中文\fSecond & <last>"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		export, reimport request.Tool
		part, want       string
	}{
		{"pdf-to-html", "webpage-to-pdf", "", "&amp; &lt;last&gt;"},
		{"pdf-to-markdown", "markdown-to-pdf", "", `& \<last\>`},
		{"pdf-to-rtf", "rtf-to-pdf", "", `\u20013?\u25991?`},
		{"pdf-to-epub", "epub-to-pdf", "EPUB/page-2.xhtml", "&amp; &lt;last&gt;"},
	} {
		t.Run(string(tc.export), func(t *testing.T) {
			var out bytes.Buffer
			format, err := Generate(t.Context(), request.Task{Tool: tc.export, Inputs: []io.ReadSeeker{bytes.NewReader(input)}}, &out, nil, nil)
			if err != nil || format.Format != tc.export.Format() {
				t.Fatalf("export = %v, %v", format.Format, err)
			}
			content := out.String()
			if tc.part != "" {
				archive, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
				if err != nil {
					t.Fatal(err)
				}
				if len(archive.File) == 0 || archive.File[0].Name != "mimetype" || archive.File[0].Method != zip.Store {
					t.Fatal("EPUB must start with its uncompressed mimetype")
				}
				content = string(mustReadArchiveFile(t, archive, tc.part))
			}
			if !strings.Contains(content, tc.want) {
				t.Fatalf("exported content lacks %q: %q", tc.want, content)
			}
			pdf, _, err := importDocument(t, tc.reimport, "round-trip", "", out.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			pages := 2
			if tc.reimport == "markdown-to-pdf" {
				pages = 1
			}
			checkConvertedPDF(t, pdf, pages, "First 中文", "Second & <last>")
		})
	}
}

func mustReadArchiveFile(t *testing.T, archive *zip.Reader, name string) []byte {
	t.Helper()
	part, err := archive.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer part.Close()
	data, err := io.ReadAll(part)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
