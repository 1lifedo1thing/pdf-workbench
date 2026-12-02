package document

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/color"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/form"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func exportedForm(ctx context.Context, src *model.Context) (form.Form, error) {
	if src.Form == nil {
		return form.Form{}, failure.NoForm
	}
	if _, xfa := src.Form.Find("XFA"); xfa {
		return form.Form{}, failure.UnsupportedForm
	}
	group, ok, err := form.ExportForm(ctx, src.XRefTable, "")
	if err != nil {
		return form.Form{}, err
	}
	if !ok || len(group.Forms) == 0 {
		return form.Form{}, failure.UnsupportedForm
	}
	return group.Forms[0], nil
}

func readFields(ctx context.Context, src *model.Context, dst io.Writer) error {
	f, err := exportedForm(ctx, src)
	if err != nil {
		return err
	}
	var fields []request.FormField
	add := func(id, name, alt, kind, value string, locked bool, options []string) {
		if name == "" {
			name = id
		}
		if alt != "" {
			name = alt
		}
		fields = append(fields, request.FormField{ID: id, Name: name, Kind: kind, Value: value, Options: options, Locked: locked})
	}
	for _, v := range f.TextFields {
		add(v.ID, v.Name, v.AltName, "text", v.Value, v.Locked, nil)
	}
	for _, v := range f.CheckBoxes {
		add(v.ID, v.Name, v.AltName, "checkbox", strconv.FormatBool(v.Value), v.Locked, nil)
	}
	for _, v := range f.RadioButtonGroups {
		add(v.ID, v.Name, v.AltName, "choice", v.Value, v.Locked, v.Options)
	}
	for _, v := range f.ComboBoxes {
		kind := "choice"
		if v.Editable {
			kind = "text"
		}
		add(v.ID, v.Name, v.AltName, kind, v.Value, v.Locked, v.Options)
	}
	for _, v := range f.DateFields {
		add(v.ID, v.Name, v.AltName, "unsupported", v.Value, true, nil)
	}
	for _, v := range f.ListBoxes {
		add(v.ID, v.Name, v.AltName, "unsupported", "", true, nil)
	}
	if len(fields) == 0 {
		return failure.UnsupportedForm
	}
	return json.NewEncoder(dst).Encode(fields)
}

func fillFields(ctx context.Context, src *model.Context, task request.Task, dst io.Writer) error {
	current, err := exportedForm(ctx, src)
	if err != nil {
		return err
	}
	var next form.Form
	for _, f := range current.TextFields {
		if value, ok := task.Fields[f.ID]; ok && !f.Locked && (f.MaxLen <= 0 || len([]rune(value)) <= f.MaxLen) {
			next.TextFields = append(next.TextFields, &form.TextField{ID: f.ID, Value: value})
		}
	}
	for _, f := range current.CheckBoxes {
		if value, ok := task.Fields[f.ID]; ok && !f.Locked && (value == "true" || value == "false") {
			next.CheckBoxes = append(next.CheckBoxes, &form.CheckBox{ID: f.ID, Value: value == "true"})
		}
	}
	for _, f := range current.RadioButtonGroups {
		if value, ok := task.Fields[f.ID]; ok && !f.Locked && slices.Contains(f.Options, value) {
			next.RadioButtonGroups = append(next.RadioButtonGroups, &form.RadioButtonGroup{ID: f.ID, Value: value})
		}
	}
	for _, f := range current.ComboBoxes {
		if value, ok := task.Fields[f.ID]; ok && !f.Locked && (f.Editable || slices.Contains(f.Options, value)) {
			next.ComboBoxes = append(next.ComboBoxes, &form.ComboBox{ID: f.ID, Value: value, Editable: f.Editable})
		}
	}
	count := len(next.TextFields) + len(next.CheckBoxes) + len(next.RadioButtonGroups) + len(next.ComboBoxes)
	if count == 0 || count != len(task.Fields) {
		return failure.InvalidOptions
	}
	data, err := json.Marshal(form.FormGroup{Forms: []form.Form{next}})
	if err != nil {
		return err
	}
	if err := rewindInputs(ctx, task.Inputs); err != nil {
		return err
	}
	return api.FillForm(ctx, task.Inputs[0], bytes.NewReader(data), dst, src.Conf)
}

func addAnnotations(ctx context.Context, src *model.Context, task request.Task, dst io.Writer) error {
	if len(task.Regions) == 0 || len(task.Regions) > 10_000 {
		return failure.InvalidOptions
	}
	annotations := make(map[int][]model.AnnotationRenderer)
	yellow := &color.SimpleColor{R: 1, G: 0.84, B: 0.12}
	blue := &color.SimpleColor{R: 0.12, G: 0.36, B: 0.9}
	for _, region := range task.Regions {
		if !validRegion(region, src.PageCount) || len(region.Text) > 4096 {
			return failure.InvalidOptions
		}
		_, _, attrs, err := src.PageDict(ctx, region.Page, false)
		if err != nil {
			return err
		}
		rect := pdfRegion(attrs, region)
		var annotation model.AnnotationRenderer
		switch region.Kind {
		case "note":
			annotation = model.NewTextAnnotation(*rect, 0, region.Text, "", "", 0, yellow, "", nil, nil, "", "", 0, 0, 0, false, "Comment")
		case "rectangle":
			annotation = model.NewAnnotation(model.AnnSquare, "", *rect, 0, "", "", "", model.AnnPrint, blue, 0, 0, 1.5)
		case "highlight":
			quad := types.QuadPoints{*types.NewQuadLiteralForRect(rect)}
			annotation = model.NewHighlightAnnotation(*rect, 0, "", "", "", model.AnnPrint, yellow, 0, 0, 0, "", nil, nil, "", "", quad)
		default:
			return failure.InvalidOptions
		}
		ref, err := annotationAppearance(src, region.Kind, rect.Width(), rect.Height())
		if err != nil {
			return err
		}
		annotations[region.Page] = append(annotations[region.Page], annotationWithAppearance{annotation, ref})
	}
	added, err := pdfcpu.AddAnnotationsMap(ctx, src, annotations, false)
	if err != nil {
		return err
	}
	if !added {
		return failure.Processing
	}
	return api.Write(ctx, src, dst, src.Conf)
}

type annotationWithAppearance struct {
	model.AnnotationRenderer
	appearance types.IndirectRef
}

func (a annotationWithAppearance) RenderDict(ctx context.Context, xref *model.XRefTable, page *types.IndirectRef) (types.Dict, error) {
	dict, err := a.AnnotationRenderer.RenderDict(ctx, xref, page)
	if err == nil {
		dict.Update("AP", types.Dict{"N": a.appearance})
	}
	return dict, err
}

func (a annotationWithAppearance) APObjNrInt() int {
	return a.appearance.ObjectNumber.Value()
}

func annotationAppearance(doc *model.Context, kind string, w, h float64) (types.IndirectRef, error) {
	resources := types.NewDict()
	var content string
	switch kind {
	case "highlight":
		resources.Update("ExtGState", types.Dict{"Tint": types.Dict{"ca": types.Float(.35), "BM": types.Name("Multiply")}})
		content = fmt.Sprintf("q /Tint gs 1 .84 .12 rg 0 0 %.6f %.6f re f Q", w, h)
	case "rectangle":
		inset := min(.75, w/4, h/4)
		content = fmt.Sprintf("q .12 .36 .9 RG %.6f w %.6f %.6f %.6f %.6f re S Q", 2*inset, inset, inset, w-2*inset, h-2*inset)
	default:
		content = fmt.Sprintf("q 1 .84 .12 rg 0 0 %.6f %.6f re f .35 .26 .08 RG %.6f w %.6f %.6f m %.6f %.6f l S Q",
			w, h, min(w, h)*.08, w*.2, h*.62, w*.8, h*.62)
	}
	stream, err := doc.NewStreamDictForBuf([]byte(content))
	if err != nil {
		return types.IndirectRef{}, err
	}
	stream.Update("Type", types.Name("XObject"))
	stream.Update("Subtype", types.Name("Form"))
	stream.Update("BBox", types.RectForDim(w, h).Array())
	stream.Update("Resources", resources)
	if err := stream.Encode(); err != nil {
		return types.IndirectRef{}, err
	}
	ref, err := doc.IndRefForNewObject(*stream)
	if err != nil {
		return types.IndirectRef{}, err
	}
	return *ref, nil
}
