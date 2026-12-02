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
	"math"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func readToolPDF(t *testing.T, data []byte) *model.Context {
	t.Helper()
	ctx, err := api.ReadValidateAndOptimize(t.Context(), bytes.NewReader(data), model.NewDefaultConfiguration(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return ctx
}

func TestCropUsesVisibleRotatedEdges(t *testing.T) {
	src := runSample(t, sample(t, "A"), request.Task{Tool: request.RotatePDF, Pages: []int{1}, Rotation: 90})
	output := runSample(t, src, request.Task{Tool: request.CropPDF, Crop: &request.Margins{Top: 10, Right: 20}})
	doc := readToolPDF(t, output)
	_, _, attrs, err := doc.PageDict(t.Context(), 1, false)
	if err != nil {
		t.Fatal(err)
	}
	box := attrs.CropBox
	if box == nil || attrs.Rotate != 90 || math.Abs(box.LL.X-10*pointsPerMM) > 0.01 || math.Abs(box.UR.Y-(500-20*pointsPerMM)) > 0.01 {
		t.Fatalf("wrong rotated crop: %v at rotation %d", box, attrs.Rotate)
	}
	var out bytes.Buffer
	task := request.Task{Tool: request.CropPDF, Crop: &request.Margins{Left: 200}, Inputs: []io.ReadSeeker{bytes.NewReader(src)}}
	if err := Run(t.Context(), task, &out); !errors.Is(err, failure.InvalidOptions) || out.Len() != 0 {
		t.Fatalf("invalid crop: %v, output %d bytes", err, out.Len())
	}
}

func TestWatermarkAndNumbers(t *testing.T) {
	var merged bytes.Buffer
	a, b := sample(t, "A"), sample(t, "B")
	if err := Merge(t.Context(), []io.ReadSeeker{bytes.NewReader(a), bytes.NewReader(b), bytes.NewReader(a)}, &merged); err != nil {
		t.Fatal(err)
	}
	numbered := runSample(t, merged.Bytes(), request.Task{
		Tool: request.NumberPDF, Pages: []int{3, 1}, Numbers: &request.Numbers{Position: "bc", Start: 7, Total: true},
	})
	doc := readToolPDF(t, numbered)
	for i, want := range []string{"7 / 2", "", "8 / 2"} {
		page, _, _, err := doc.PageDict(t.Context(), i+1, false)
		if err != nil {
			t.Fatal(err)
		}
		res, err := doc.DereferenceDict(page["Resources"])
		if err != nil {
			t.Fatal(err)
		}
		objects, err := doc.DereferenceDict(res["XObject"])
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, obj := range objects {
			stream, _, err := doc.DereferenceStreamDict(obj)
			if err == nil && stream != nil && stream.Decode() == nil && bytes.Contains(stream.Content, []byte(want)) {
				found = true
			}
		}
		if found != (want != "") {
			t.Fatalf("page %d, could not verify page number %q with resources %v", i+1, want, objects)
		}
	}
	for _, useImage := range []bool{false, true} {
		var out bytes.Buffer
		task := request.Task{Tool: request.WatermarkPDF, Pages: []int{2}, Inputs: []io.ReadSeeker{bytes.NewReader(merged.Bytes())},
			Watermark: &request.Watermark{Text: "机密 Draft", Image: useImage, Position: "c", Rotation: 45, Opacity: 30, Size: 60}}
		if useImage {
			task.Inputs = append(task.Inputs, bytes.NewReader(toolPNG(t, 30, 45)))
		}
		if err := Run(t.Context(), task, &out); err != nil {
			t.Fatal(err)
		}
		assertPages(t, out.Bytes(), markedPage{"Page A", 300, 500, 0}, markedPage{"Page B", 400, 500, 0}, markedPage{"Page A", 300, 500, 0})
		doc := readToolPDF(t, out.Bytes())
		for i := 1; i <= 3; i++ {
			page, _, _, err := doc.PageDict(t.Context(), i, false)
			if err != nil {
				t.Fatal(err)
			}
			content, err := doc.PageContent(page, i)
			if err != nil || bytes.Contains(content, []byte("/Artifact")) != (i == 2) {
				t.Fatalf("watermark on page %d: %s (%v)", i, content, err)
			}
		}
	}
}

func TestEditDocumentMetadata(t *testing.T) {
	src := readToolPDF(t, sample(t, "A"))
	dict := types.Dict{"Author": types.StringLiteral("previous"), "Creator": types.StringLiteral("keep me")}
	var err error
	src.Info, err = src.IndRefForNewObject(dict)
	if err != nil {
		t.Fatal(err)
	}
	xmp := []byte(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><r:RDF xmlns:r="` + rdfNS + `">
<r:Description r:about="" xmlns:d="` + dcNS + `" d:creator="old"><d:title>Old</d:title><d:identifier>preserve &amp; keep</d:identifier></r:Description>
</r:RDF></x:xmpmeta>`)
	stream, err := src.NewStreamDictForBuf(xmp)
	if err != nil {
		t.Fatal(err)
	}
	stream.InsertName("Type", "Metadata")
	stream.InsertName("Subtype", "XML")
	if err := stream.Encode(); err != nil {
		t.Fatal(err)
	}
	ref, err := src.IndRefForNewObject(*stream)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := src.Catalog()
	root.Update("Metadata", *ref)
	src.Conf.PreserveInfoDict = true
	var input bytes.Buffer
	if err := api.Write(t.Context(), src, &input, src.Conf); err != nil {
		t.Fatal(err)
	}
	title, clear := "新标题 & Title", ""
	data := runSample(t, input.Bytes(), request.Task{Tool: request.MetadataPDF, Metadata: &request.Metadata{Title: &title, Author: &clear}})
	doc := readToolPDF(t, data)
	if doc.Title != title || doc.Author != "" || doc.Creator != "keep me" {
		t.Fatalf("Info: title=%q author=%q creator=%q", doc.Title, doc.Author, doc.Creator)
	}
	root, _ = doc.Catalog()
	stream, _, err = doc.DereferenceStreamDict(root["Metadata"])
	if err != nil || stream.Decode() != nil ||
		!bytes.Contains(stream.Content, []byte("新标题 &amp; Title")) ||
		!bytes.Contains(stream.Content, []byte("preserve &amp; keep")) ||
		bytes.Contains(stream.Content, []byte(`d:creator="old"`)) || bytes.Contains(stream.Content, []byte("<d:title>Old</d:title>")) {
		t.Fatalf("XMP: %v (%v)", stream, err)
	}
}

func toolPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	pixels := image.NewNRGBA(image.Rect(0, 0, w, h))
	pixels.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 128})
	var data bytes.Buffer
	if err := png.Encode(&data, pixels); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestImageToolsAndScanCompression(t *testing.T) {
	pixels := image.NewGray(image.Rect(0, 0, 2300, 1200))
	for i := range pixels.Pix {
		pixels.Pix[i] = byte((i + i/2300*7) % 256)
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, pixels, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	var imported bytes.Buffer
	task := request.Task{Tool: request.ImagesToPDF, Import: &request.ImageImport{Paper: "A4", Margin: 10},
		Inputs: []io.ReadSeeker{bytes.NewReader(jpg.Bytes()), bytes.NewReader(toolPNG(t, 40, 80))}}
	if err := Run(t.Context(), task, &imported); err != nil {
		t.Fatal(err)
	}
	doc := readToolPDF(t, imported.Bytes())
	if doc.PageCount != 2 {
		t.Fatalf("pages = %d", doc.PageCount)
	}
	for i := 1; i <= 2; i++ {
		_, _, attr, err := doc.PageDict(t.Context(), i, false)
		if err != nil || (attr.MediaBox.Width() > attr.MediaBox.Height()) != (i == 1) {
			t.Fatalf("page %d: %v, %v", i, attr, err)
		}
	}
	var compressed bytes.Buffer
	task = request.Task{Tool: request.CompressPDF, Inputs: []io.ReadSeeker{bytes.NewReader(imported.Bytes())}}
	info, err := Generate(t.Context(), task, &compressed, func() error { compressed.Reset(); return nil }, nil)
	if err != nil || info.OriginalUsed || info.OutputBytes >= info.OriginalBytes {
		t.Fatalf("compression: %+v %v", info, err)
	}
	shrunk := readToolPDF(t, compressed.Bytes())
	found := false
	for _, obj := range shrunk.Optimize.ImageObjects {
		if w := obj.ImageDict.IntEntry("Width"); w != nil && *w == 2000 {
			found = true
		}
	}
	if !found || shrunk.PageCount != 2 {
		t.Fatalf("expected downsampled scan and 2 pages")
	}
	for _, c := range []struct {
		input     []byte
		kind, ext string
		w, h      int
	}{
		{sample(t, "A"), "jpeg", "jpg", 300, 500},
		{imported.Bytes(), "png", "png", 842, 595},
	} {
		var out bytes.Buffer
		format, err := ExportImages(t.Context(), request.Task{Tool: request.PDFToImages,
			Inputs: []io.ReadSeeker{bytes.NewReader(c.input)}, Export: &request.ImageExport{Kind: c.kind, DPI: 72}}, &out, nil)
		if err != nil {
			t.Fatal(err)
		}
		var src io.Reader = bytes.NewReader(out.Bytes())
		if c.kind == "png" {
			archive, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
			if err != nil || len(archive.File) != 2 || archive.File[0].Name != "page-001.png" || archive.File[1].Name != "page-002.png" {
				t.Fatalf("bad ZIP: %v", err)
			}
			item, err := archive.File[0].Open()
			if err != nil {
				t.Fatal(err)
			}
			defer item.Close()
			src = item
		} else if format.Name != "page-001."+c.ext || format.MIME != "image/jpeg" {
			t.Fatalf("bad format: %+v", format)
		}
		image, name, err := image.DecodeConfig(src)
		if err != nil || name != c.kind || math.Abs(float64(image.Width-c.w)) > 1 || math.Abs(float64(image.Height-c.h)) > 1 {
			t.Fatalf("unexpected image: %+v %s %v", image, name, err)
		}
	}
}
