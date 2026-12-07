package document

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

const summaryDestination = "摘要"

func TestOrganizePages(t *testing.T) {
	var merged bytes.Buffer
	if err := Merge(t.Context(), []io.ReadSeeker{
		bytes.NewReader(navigationFixture(t, "A", true, false)),
		bytes.NewReader(navigationFixture(t, "B", false, false)),
	}, &merged); err != nil {
		t.Fatal(err)
	}
	data := runSample(t, merged.Bytes(), request.Task{
		Tool: request.OrganizePDF, Order: []int{3, 2}, PageRotations: map[int]int{3: 270, 2: 90},
	})
	assertPages(t, data, markedPage{"Page B", 400, 500, 270}, markedPage{"Page B", 400, 500, 90})
	doc := readNavigationOutput(t, data)
	assertOutline(t, doc, "A", 0, "Detail", 2, "B", 1)
	assertNamedTarget(t, doc, summaryDestination, 2)
	assertNamedTarget(t, doc, summaryDestination+" (2)", 1)
	for _, tc := range []struct {
		order []int
		turns map[int]int
		err   error
	}{
		{nil, nil, failure.KeepOnePage},
		{[]int{2, 2}, nil, failure.InvalidOptions},
		{[]int{2}, map[int]int{1: 90}, failure.InvalidOptions},
		{[]int{2}, map[int]int{2: 45}, failure.InvalidOptions},
	} {
		task := request.Task{Tool: request.OrganizePDF, Order: tc.order, PageRotations: tc.turns,
			Inputs: []io.ReadSeeker{bytes.NewReader(merged.Bytes())}}
		if err := Run(t.Context(), task, io.Discard); !errors.Is(err, tc.err) {
			t.Fatalf("organize %v with rotations %v = %v, want %v", tc.order, tc.turns, err, tc.err)
		}
	}
}

func TestMergeKeepsNamesAfterUnnamedInput(t *testing.T) {
	var out bytes.Buffer
	inputs := []io.ReadSeeker{
		bytes.NewReader(sample(t, "A")),
		bytes.NewReader(navigationFixture(t, "A", false, false)),
		bytes.NewReader(navigationFixture(t, "B", false, false)),
	}
	if err := Merge(t.Context(), inputs, &out); err != nil {
		t.Fatal(err)
	}
	doc := readNavigationOutput(t, out.Bytes())
	assertNamedTarget(t, doc, summaryDestination, 2)
	assertNamedTarget(t, doc, summaryDestination+" (2)", 3)
	assertNavigationLinks(t, doc, 2, 2, false)
	assertNavigationLinks(t, doc, 3, 3, false)
}

func TestReorderWithIndirectPageType(t *testing.T) {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Count 2 /Kids [3 0 R 4 0 R] /Resources << >> >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 300] >>",
		"<< /Type 5 0 R /Parent 2 0 R /MediaBox [0 0 220 300] >>",
		"/Page",
	}
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = pdf.Len()
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	data := runSample(t, pdf.Bytes(), request.Task{Tool: request.ReorderPDF, Order: []int{2, 1}})
	doc := readNavigationOutput(t, data)
	dims, err := api.PageDims(t.Context(), bytes.NewReader(data), nil)
	if err != nil || doc.PageCount != 2 || len(dims) != 2 || dims[0].Width != 220 || dims[1].Width != 200 {
		t.Fatalf("reordered pages: %v, %v", dims, err)
	}
}

func TestPageLinkActionsAndURIBase(t *testing.T) {
	doc := readNavigationOutput(t, navigationFixture(t, "A", true, false))
	base := types.StringLiteral("https://example.com/docs/")
	baseRef, err := doc.IndRefForNewObject(base)
	if err != nil {
		t.Fatal(err)
	}
	doc.RootDict["URI"] = types.Dict{"Base": *baseRef}
	addURI := func(uri string) types.Dict {
		return types.Dict{"S": types.Name("URI"), "URI": types.StringLiteral(uri)}
	}
	actions := pageLinkActions(t, doc, 1)
	jump := actions[0]
	jump["Next"] = types.Array{addURI("help.html"), addURI("index.html")}
	jumpRef, err := doc.IndRefForNewObject(jump)
	if err != nil {
		t.Fatal(err)
	}
	webLink := actions[1]
	webLink["URI"] = types.StringLiteral("appendix.html")
	webLink["Next"] = *jumpRef
	page, _, _, err := doc.PageDict(t.Context(), 1, false)
	if err != nil {
		t.Fatal(err)
	}
	annots, err := doc.DereferenceArray(page["Annots"])
	if err != nil {
		t.Fatal(err)
	}
	local, err := doc.DereferenceDict(annots[0])
	if err != nil {
		t.Fatal(err)
	}
	local["A"] = *jumpRef
	var input bytes.Buffer
	if err := api.WriteContext(t.Context(), doc, &input); err != nil {
		t.Fatal(err)
	}

	data := runSample(t, input.Bytes(), request.Task{Tool: request.ReorderPDF, Order: []int{2, 1}})
	doc = readNavigationOutput(t, data)
	actions = pageLinkActions(t, doc, 2)
	assertTarget(t, doc, actions[0]["D"], 1)
	next, err := doc.DereferenceDict(actions[1]["Next"])
	if err != nil {
		t.Fatal(err)
	}
	assertTarget(t, doc, next["D"], 1)
	assertActionURIs(t, actionArray(t, doc, next), "help.html", "index.html")

	data = runSample(t, input.Bytes(), request.Task{Tool: request.ExtractPDF, Pages: []int{1}})
	doc = readNavigationOutput(t, data)
	uri, err := doc.DereferenceDict(doc.RootDict["URI"])
	if err != nil || uri["Base"] != base {
		t.Fatalf("expected URI base %s, got %v (%v)", base, uri, err)
	}
	actions = pageLinkActions(t, doc, 1)
	assertActionURIs(t, actions, "help.html", "appendix.html")
	assertActionURIs(t, actionArray(t, doc, actions[0]), "index.html")
	promoted, err := doc.DereferenceDict(actions[1]["Next"])
	if err != nil {
		t.Fatal(err)
	}
	assertActionURIs(t, []types.Dict{promoted}, "help.html")
	assertActionURIs(t, actionArray(t, doc, promoted), "index.html")
}

func pageLinkActions(t *testing.T, doc *model.Context, page int) []types.Dict {
	t.Helper()
	dict, _, _, err := doc.PageDict(t.Context(), page, false)
	if err != nil {
		t.Fatal(err)
	}
	annots, err := doc.DereferenceArray(dict["Annots"])
	if err != nil {
		t.Fatal(err)
	}
	var actions []types.Dict
	for _, ref := range annots {
		annot, err := doc.DereferenceDict(ref)
		if err != nil {
			t.Fatal(err)
		}
		action, err := doc.DereferenceDict(annot["A"])
		if err != nil {
			t.Fatal(err)
		}
		if action != nil {
			actions = append(actions, action)
		}
	}
	if len(actions) != 2 {
		t.Fatalf("expected two link actions on page %d, got %v", page, actions)
	}
	return actions
}

func actionArray(t *testing.T, doc *model.Context, parent types.Dict) []types.Dict {
	t.Helper()
	values, err := doc.DereferenceArray(parent["Next"])
	if err != nil || len(values) == 0 {
		t.Fatalf("expected a nonempty action array, got %v (%v)", parent["Next"], err)
	}
	actions := make([]types.Dict, len(values))
	for i, value := range values {
		actions[i], err = doc.DereferenceDict(value)
		if err != nil {
			t.Fatal(err)
		}
	}
	return actions
}

func assertActionURIs(t *testing.T, actions []types.Dict, want ...string) {
	t.Helper()
	var got []string
	for _, action := range actions {
		if action["S"] != types.Name("URI") || action.StringEntry("URI") == nil {
			t.Fatalf("expected URI action, got %v", action)
		}
		got = append(got, *action.StringEntry("URI"))
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("URI actions = %q, want %q", got, want)
	}
}

func TestPageNavigation(t *testing.T) {
	a := navigationFixture(t, "A", true, false)
	for _, tc := range []struct {
		name   string
		legacy bool
	}{{"name tree", false}, {"legacy destinations", true}} {
		t.Run(tc.name, func(t *testing.T) {
			b := navigationFixture(t, "B", false, tc.legacy)
			var merged bytes.Buffer
			if err := Merge(t.Context(), []io.ReadSeeker{bytes.NewReader(a), bytes.NewReader(b)}, &merged); err != nil {
				t.Fatal(err)
			}
			data := merged.Bytes()
			doc := readNavigationOutput(t, data)
			assertNamedTarget(t, doc, summaryDestination, 2)
			assertNamedTarget(t, doc, summaryDestination+" (2)", 3)
			assertNavigationLinks(t, doc, 1, 2, true)
			assertNavigationLinks(t, doc, 3, 3, false)
			assertOutline(t, doc, "A", 1, "Detail", 2, "B", 3)

			reordered := runSample(t, data, request.Task{Tool: request.ReorderPDF, Order: []int{3, 1, 2}})
			doc = readNavigationOutput(t, reordered)
			assertNamedTarget(t, doc, summaryDestination, 3)
			assertNamedTarget(t, doc, summaryDestination+" (2)", 1)
			assertNavigationLinks(t, doc, 2, 3, true)
			assertNavigationLinks(t, doc, 1, 1, false)
			assertOutline(t, doc, "A", 2, "Detail", 3, "B", 1)

			deleted := runSample(t, data, request.Task{Tool: request.DeletePDF, Pages: []int{1}})
			doc = readNavigationOutput(t, deleted)
			assertOutline(t, doc, "A", 0, "Detail", 1, "B", 2)

			extracted := runSample(t, data, request.Task{Tool: request.ExtractPDF, Pages: []int{1}})
			doc = readNavigationOutput(t, extracted)
			assertNavigationLinks(t, doc, 1, 0, true)
			assertNamedTarget(t, doc, summaryDestination, 0)

			split := runSample(t, data, request.Task{Tool: request.SplitPDF, SplitPoints: []int{1}})
			archive, err := zip.NewReader(bytes.NewReader(split), int64(len(split)))
			if err != nil {
				t.Fatal(err)
			}
			if len(archive.File) != 2 {
				t.Fatalf("split produced %d files", len(archive.File))
			}
			first := readSplitNavigationOutput(t, archive.File[0])
			assertNavigationLinks(t, first, 1, 0, true)
			assertNamedTarget(t, first, summaryDestination, 0)
			second := readSplitNavigationOutput(t, archive.File[1])
			assertOutline(t, second, "A", 0, "Detail", 1, "B", 2)
			assertNamedTarget(t, second, summaryDestination, 1)
			assertNamedTarget(t, second, summaryDestination+" (2)", 2)
		})
	}
}

func navigationFixture(t *testing.T, title string, twoPages, legacy bool) []byte {
	t.Helper()
	data := sample(t, title)
	if twoPages {
		var out bytes.Buffer
		if err := api.MergeRaw(t.Context(), []io.ReadSeeker{bytes.NewReader(data), bytes.NewReader(sample(t, "B"))}, &out, false, nil); err != nil {
			t.Fatal(err)
		}
		data = out.Bytes()
	}
	doc := readNavigationOutput(t, data)
	first, firstRef, _, err := doc.PageDict(t.Context(), 1, false)
	if err != nil {
		t.Fatal(err)
	}
	lastRef, err := doc.PageDictIndRef(t.Context(), doc.PageCount)
	if err != nil {
		t.Fatal(err)
	}
	dest := types.Array{*lastRef, types.Name("XYZ"), types.Integer(12), nil, types.Float(1.5)}
	name := types.Object(types.NewHexLiteral([]byte(types.EncodeUTF16String(summaryDestination))))
	if legacy {
		// A catalog-level Dests dictionary uses PDF name keys.
		doc.RootDict["Dests"] = types.Dict{summaryDestination: types.Dict{"D": dest}}
		name = types.Name(summaryDestination)
	} else {
		doc.RootDict["Names"] = types.Dict{"Dests": types.Dict{"Names": types.Array{name, dest}}}
	}

	link := func(action types.Dict) types.Object {
		dict := types.Dict{
			"Type": types.Name("Annot"), "Subtype": types.Name("Link"), "P": *firstRef,
			"Rect": types.Array{types.Integer(0), types.Integer(0), types.Integer(20), types.Integer(20)},
		}
		for key, value := range action {
			dict[key] = value
		}
		ref, err := doc.IndRefForNewObject(dict)
		if err != nil {
			t.Fatal(err)
		}
		return *ref
	}
	annots := types.Array{link(types.Dict{"A": types.Dict{"S": types.Name("GoTo"), "D": name}})}
	if twoPages {
		annots = append(annots,
			link(types.Dict{"Dest": dest}),
			link(types.Dict{"A": types.Dict{"S": types.Name("URI"), "URI": types.StringLiteral("https://example.com/")}}),
		)
	}
	annotsRef, err := doc.IndRefForNewObject(annots)
	if err != nil {
		t.Fatal(err)
	}
	first["Annots"] = *annotsRef

	outlines := types.Dict{"Type": types.Name("Outlines"), "Count": types.Integer(1)}
	outlinesRef, err := doc.IndRefForNewObject(outlines)
	if err != nil {
		t.Fatal(err)
	}
	item := types.Dict{"Title": types.StringLiteral(title), "Parent": *outlinesRef, "Dest": name}
	firstOutline, err := doc.IndRefForNewObject(item)
	if err != nil {
		t.Fatal(err)
	}
	if twoPages {
		item["Dest"] = types.Array{*firstRef, types.Name("Fit")}
		child, err := doc.IndRefForNewObject(types.Dict{
			"Title": types.StringLiteral("Detail"), "Parent": *firstOutline, "Dest": name,
		})
		if err != nil {
			t.Fatal(err)
		}
		item["First"], item["Last"], item["Count"] = *child, *child, types.Integer(-1)
	}
	outlines["First"], outlines["Last"] = *firstOutline, *firstOutline
	doc.RootDict["Outlines"] = *outlinesRef
	var out bytes.Buffer
	if err := api.WriteContext(t.Context(), doc, &out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func readNavigationOutput(t *testing.T, data []byte) *model.Context {
	t.Helper()
	if os.Getenv("PDF_WORKBENCH_QPDF_CHECK") == "1" {
		path := filepath.Join(t.TempDir(), "navigation.pdf")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.CommandContext(t.Context(), "qpdf", "--check", path).CombinedOutput(); err != nil {
			t.Fatalf("qpdf --check: %v\n%s", err, out)
		}
	}
	doc, err := api.ReadAndValidate(t.Context(), bytes.NewReader(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func readSplitNavigationOutput(t *testing.T, file *zip.File) *model.Context {
	t.Helper()
	r, err := file.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return readNavigationOutput(t, data)
}

func assertNamedTarget(t *testing.T, doc *model.Context, name string, want int) {
	t.Helper()
	if want == 0 {
		if _, err := doc.DereferenceDestArray(t.Context(), name); err == nil {
			t.Fatalf("named destination %q should be absent", name)
		}
		return
	}
	assertTarget(t, doc, types.NewHexLiteral([]byte(types.EncodeUTF16String(name))), want)
}

func assertTarget(t *testing.T, doc *model.Context, value types.Object, want int) {
	t.Helper()
	if want == 0 {
		if value != nil {
			t.Fatalf("expected a heading without a target, got %v", value)
		}
		return
	}
	got, err := pdfcpu.PageNrFromDestination(t.Context(), doc, value)
	if err != nil || got != want {
		t.Fatalf("destination %v jumps to page %d, want %d (%v)", value, got, want, err)
	}
}

func assertNavigationLinks(t *testing.T, doc *model.Context, page, target int, wantWeb bool) {
	t.Helper()
	dict, _, _, err := doc.PageDict(t.Context(), page, false)
	if err != nil {
		t.Fatal(err)
	}
	annots, err := doc.DereferenceArray(dict["Annots"])
	if err != nil {
		t.Fatal(err)
	}
	var local, web int
	for _, ref := range annots {
		annot, err := doc.DereferenceDict(ref)
		if err != nil {
			t.Fatal(err)
		}
		if value := annot["Dest"]; value != nil {
			assertTarget(t, doc, value, target)
			dest, err := doc.DereferenceArray(value)
			if err != nil || !reflect.DeepEqual(dest[1:], types.Array{types.Name("XYZ"), types.Integer(12), nil, types.Float(1.5)}) {
				t.Fatalf("destination lost its view parameters: %v (%v)", dest, err)
			}
			local++
			continue
		}
		action, err := doc.DereferenceDict(annot["A"])
		if err != nil {
			t.Fatal(err)
		}
		switch action["S"] {
		case types.Name("GoTo"):
			assertTarget(t, doc, action["D"], target)
			local++
		case types.Name("URI"):
			if action["URI"] != types.StringLiteral("https://example.com/") {
				t.Fatalf("unexpected web link %v", action["URI"])
			}
			web++
		}
	}
	wantLocal := 0
	if target != 0 {
		wantLocal = 1
		if wantWeb {
			wantLocal = 2
		}
	}
	wantWebCount := 0
	if wantWeb {
		wantWebCount = 1
	}
	if local != wantLocal || web != wantWebCount {
		t.Fatalf("page %d has %d local and %d web links", page, local, web)
	}
}

func assertOutline(t *testing.T, doc *model.Context, title string, page int, childTitle string, childPage int, nextTitle string, nextPage int) {
	t.Helper()
	root, err := doc.DereferenceDict(doc.RootDict["Outlines"])
	if err != nil || root == nil {
		t.Fatalf("missing outline root: %v", err)
	}
	item := assertOutlineItem(t, doc, root["First"], title, page)
	assertOutlineItem(t, doc, item["Next"], nextTitle, nextPage)
	assertOutlineItem(t, doc, item["First"], childTitle, childPage)
	if count := item.IntEntry("Count"); count == nil || *count != -1 {
		t.Fatalf("outline %q should stay collapsed", title)
	}
}

func assertOutlineItem(t *testing.T, doc *model.Context, ref types.Object, title string, page int) types.Dict {
	t.Helper()
	item, err := doc.DereferenceDict(ref)
	if err != nil || item["Title"] != types.StringLiteral(title) {
		t.Fatalf("expected outline %q, got %v (%v)", title, item, err)
	}
	assertTarget(t, doc, item["Dest"], page)
	return item
}
