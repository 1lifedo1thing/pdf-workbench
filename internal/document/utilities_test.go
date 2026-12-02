package document

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
	"pdfworkbench/internal/preview"
)

func TestPasswordAndInformation(t *testing.T) {
	input := sample(t, "A")
	protected := runSample(t, input, request.Task{Tool: request.ProtectPDF, Password: "known-test-password"})
	conf := model.NewDefaultConfiguration()
	conf.UserPW = "known-test-password"
	secured, err := api.ReadAndValidate(t.Context(), bytes.NewReader(protected), conf)
	if err != nil || secured.E == nil || secured.E.L != 256 {
		t.Fatalf("encrypted context: %v", err)
	}
	var out bytes.Buffer
	wrong := request.Task{Tool: request.UnlockPDF, Password: "incorrect", Inputs: []io.ReadSeeker{bytes.NewReader(protected)}}
	if err := Run(t.Context(), wrong, &out); !errors.Is(err, failure.WrongPassword) || out.Len() != 0 {
		t.Fatalf("wrong password: %v", err)
	}
	unlocked := runSample(t, protected, request.Task{Tool: request.UnlockPDF, Password: "known-test-password"})
	assertPages(t, unlocked, markedPage{"Page A", 300, 500, 0})
	for _, src := range [][]byte{input, protected} {
		data := runSample(t, src, request.Task{Tool: request.InfoPDF})
		var info request.PDFInfo
		if err := json.Unmarshal(data, &info); err != nil || info.Version == "" {
			t.Fatalf("info %s: %v", data, err)
		}
		if !info.Encrypted && (info.PageCount != 1 || len(info.Sizes) != 1 || len(info.Fonts) != 1) {
			t.Fatalf("missing document information: %+v", info)
		}
	}
}

func TestLayouts(t *testing.T) {
	a, b := sample(t, "A"), sample(t, "B")
	var input bytes.Buffer
	if err := Merge(t.Context(), []io.ReadSeeker{bytes.NewReader(a), bytes.NewReader(b), bytes.NewReader(a)}, &input); err != nil {
		t.Fatal(err)
	}
	rotated := runSample(t, input.Bytes(), request.Task{Tool: request.RotatePDF, Pages: []int{2}, Rotation: 90})
	fit := runSample(t, rotated, request.Task{Tool: request.ResizePDF, Layout: &request.Layout{Paper: "custom", Width: 100, Height: 200}})
	sizes, err := api.PageDims(t.Context(), bytes.NewReader(fit), nil)
	if err != nil || len(sizes) != 3 {
		t.Fatalf("sizes: %v %v", sizes, err)
	}
	for _, dim := range sizes {
		if dim.Width < 283 || dim.Width > 284 || dim.Height < 566 || dim.Height > 568 {
			t.Fatalf("custom layout %v", sizes)
		}
	}
	for _, test := range []struct {
		tool  request.Tool
		pages int
	}{
		{request.NUpPDF, 2}, {request.BookletPDF, 2}, {request.HalvePDF, 4},
	} {
		task := request.Task{Tool: test.tool, Layout: &request.Layout{PerSheet: 2}}
		if test.tool == request.HalvePDF {
			task.Pages = []int{2}
		}
		data := runSample(t, rotated, task)
		doc := readToolPDF(t, data)
		if doc.PageCount != test.pages {
			t.Errorf("%s: page count %d, want %d", test.tool, doc.PageCount, test.pages)
		}
		if test.tool == request.HalvePDF {
			for i, x := range []float64{0, 250} {
				_, _, attrs, err := doc.PageDict(t.Context(), i+2, false)
				if err != nil || attrs.MediaBox.Width() != 400 || attrs.MediaBox.Height() != 250 || attrs.MediaBox.LL.Y != x {
					t.Fatalf("rotated half %d: %v %v", i, attrs, err)
				}
			}
		}
	}
}

func TestTextImageExtractionAndRedaction(t *testing.T) {
	a := sample(t, "A")
	text := runSample(t, a, request.Task{Tool: request.PDFToText})
	if !strings.Contains(string(text), "Page A") {
		t.Fatalf("exported text %q", text)
	}
	imgPDF := runSample(t, toolPNG(t, 80, 120), request.Task{Tool: request.ImagesToPDF, Import: &request.ImageImport{Paper: "A4", Margin: 5}})
	var input bytes.Buffer
	if err := Merge(t.Context(), []io.ReadSeeker{bytes.NewReader(imgPDF), bytes.NewReader(imgPDF)}, &input); err != nil {
		t.Fatal(err)
	}
	data := runSample(t, input.Bytes(), request.Task{Tool: request.EmbeddedImages})
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) != 1 {
		t.Fatalf("expected one stored image: %v %v", archive, err)
	}
	const marker = "original-document-secret-marker"
	source := readToolPDF(t, a)
	source.Conf.PreserveInfoDict = true
	source.Info, err = source.IndRefForNewObject(types.Dict{"Title": types.StringLiteral(marker)})
	if err != nil {
		t.Fatal(err)
	}
	if err := source.AddAttachment(t.Context(), model.Attachment{
		Reader: strings.NewReader(marker), ID: "marker.txt", FileName: "marker.txt",
	}, false); err != nil {
		t.Fatal(err)
	}
	var original bytes.Buffer
	if err := api.Write(t.Context(), source, &original, source.Conf); err != nil {
		t.Fatal(err)
	}
	out := runSample(t, original.Bytes(), request.Task{Tool: request.RedactPDF, Regions: []request.Region{{Page: 1, Width: .5, Height: .5}}})
	doc, err := preview.Open(t.Context(), bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	found, err := doc.Text(1)
	if err != nil || found != "" {
		t.Fatalf("redaction retained text %q %v", found, err)
	}
	raw := readToolPDF(t, out)
	if raw.Title != "" || bytes.Contains(out, []byte(marker)) {
		t.Fatal("redaction retained original document information")
	}
	root, err := raw.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"AcroForm", "Metadata", "Names", "Outlines"} {
		if _, ok := root.Find(key); ok {
			t.Fatalf("unexpected %s in redaction", key)
		}
	}
	var rendered bytes.Buffer
	if err := doc.EncodePage(t.Context(), 1, 72, "png", &rendered); err != nil {
		t.Fatal(err)
	}
	pixels, err := png.Decode(&rendered)
	if err != nil {
		t.Fatal(err)
	}
	if color.GrayModel.Convert(pixels.At(25, 25)) != (color.Gray{Y: 0}) || color.GrayModel.Convert(pixels.At(225, 350)) != (color.Gray{Y: 255}) {
		t.Fatal("redaction pixel bounds do not match the selected rectangle")
	}
}

func TestAnnotations(t *testing.T) {
	out := runSample(t, sample(t, "A"), request.Task{Tool: request.AnnotatePDF, Regions: []request.Region{
		{Page: 1, X: .1, Y: .1, Width: .2, Height: .1, Kind: "note", Text: "测试"},
		{Page: 1, X: .1, Y: .3, Width: .2, Height: .1, Kind: "rectangle"},
		{Page: 1, X: .1, Y: .5, Width: .2, Height: .1, Kind: "highlight"},
	}})
	doc := readToolPDF(t, out)
	page, _, _, err := doc.PageDict(t.Context(), 1, false)
	if err != nil {
		t.Fatal(err)
	}
	annotations, err := doc.DereferenceArray(page["Annots"])
	if err != nil || len(annotations) != 3 {
		t.Fatalf("annotations %v %v", annotations, err)
	}
	for index, tag := range []types.Name{"Text", "Square", "Highlight"} {
		item, err := doc.DereferenceDict(annotations[index])
		if err != nil || item["Subtype"] != tag {
			t.Fatalf("annotation %d: %v %v", index, item, err)
		}
	}
}

func TestSearchableLayer(t *testing.T) {
	src := readToolPDF(t, sample(t, "A"))
	if err := addSearchableLayer(t.Context(), src, 1, 600, 1000, []recognizedWord{
		{x: 50, y: 55, w: 144, h: 32, text: "机密测试"},
		{x: 216, y: 55, w: 160, h: 32, text: "Searchable"},
	}); err != nil {
		t.Fatal(err)
	}
	var result bytes.Buffer
	if err := api.Write(t.Context(), src, &result, src.Conf); err != nil {
		t.Fatal(err)
	}
	readToolPDF(t, result.Bytes())
	text := runSample(t, result.Bytes(), request.Task{Tool: request.PDFToText})
	if !bytes.Contains(text, []byte("机密测试")) || !bytes.Contains(text, []byte("Searchable")) || !bytes.Contains(text, []byte("Page A")) {
		t.Fatalf("missing OCR Unicode mapping or existing text: %q", text)
	}
}

func TestFillForm(t *testing.T) {
	src := readToolPDF(t, sample(t, "A"))
	page, parent, _, err := src.PageDict(t.Context(), 1, false)
	if err != nil {
		t.Fatal(err)
	}
	helvetica, err := src.IndRefForNewObject(types.Dict{"Type": types.Name("Font"), "Subtype": types.Name("Type1"), "BaseFont": types.Name("Helvetica")})
	if err != nil {
		t.Fatal(err)
	}
	makeText := func(name, value string, y int) types.IndirectRef {
		r, err := src.IndRefForNewObject(types.Dict{"Type": types.Name("Annot"), "Subtype": types.Name("Widget"),
			"FT": types.Name("Tx"), "T": types.StringLiteral(name), "V": types.StringLiteral(value), "DA": types.StringLiteral("/Helv 11 Tf 0 g"),
			"P": *parent, "Rect": types.NewIntegerArray(20, y, 180, y+24), "F": types.Integer(4)})
		if err != nil {
			t.Fatal(err)
		}
		return *r
	}
	fields := types.Array{makeText("first", "before", 300), makeText("second", "keep", 260)}
	page.Update("Annots", fields)
	root, err := src.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	root.Update("AcroForm", types.Dict{"Fields": fields, "DA": types.StringLiteral("/Helv 11 Tf 0 g"),
		"DR": types.Dict{"Font": types.Dict{"Helv": *helvetica}}})
	var pdf bytes.Buffer
	if err := api.Write(t.Context(), src, &pdf, src.Conf); err != nil {
		t.Fatal(err)
	}
	list := func(data []byte) []request.FormField {
		t.Helper()
		result := runSample(t, data, request.Task{Tool: request.FormFields})
		var decoded []request.FormField
		if err := json.Unmarshal(result, &decoded); err != nil || len(decoded) != 2 {
			t.Fatalf("fields %q %v", result, err)
		}
		return decoded
	}
	first := list(pdf.Bytes())[0]
	out := runSample(t, pdf.Bytes(), request.Task{Tool: request.FillPDF, Fields: map[string]string{first.ID: "after"}})
	actual := list(out)
	if actual[0].Value != "after" || actual[1].Value != "keep" {
		t.Fatalf("field values: %+v", actual)
	}
}

func TestOfflineOCR(t *testing.T) {
	text, err := textWatermark("PDF Workbench", nil)
	if err != nil {
		t.Fatal(err)
	}
	glyphs, err := png.Decode(text)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 900, 1100))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(img, glyphs.Bounds().Add(image.Pt(70, 120)), glyphs, glyphs.Bounds().Min, draw.Over)
	var input bytes.Buffer
	if err := png.Encode(&input, img); err != nil {
		t.Fatal(err)
	}
	doc := runSample(t, input.Bytes(), request.Task{Tool: request.ImagesToPDF, Import: &request.ImageImport{Paper: "A4", Margin: 10}})
	output := runSample(t, doc, request.Task{Tool: request.OCRPDF, OCRLanguage: "eng"})
	extracted := runSample(t, output, request.Task{Tool: request.PDFToText})
	if !strings.Contains(string(extracted), "PDF Workbench") {
		t.Fatalf("OCR output text %q", extracted)
	}
}
