package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/request"
)

var imageFileTypes = []string{"image/jpeg", "image/png", ".jpg", ".jpeg", ".png"}

func importImageTypes(kind string) []string {
	switch kind {
	case "jpeg":
		return []string{"image/jpeg", ".jpg", ".jpeg"}
	case "png":
		return []string{"image/png", ".png"}
	case "webp":
		return []string{"image/webp", ".webp"}
	case "tiff":
		return []string{"image/tiff", ".tif", ".tiff"}
	default:
		return append(slices.Clone(imageFileTypes), "image/webp", "image/tiff", ".webp", ".tif", ".tiff")
	}
}

func (e *editor) isImageImport() bool {
	_, ok := e.tool.ImageImportKind()
	return ok
}

func (e *editor) settingsTool() request.Tool {
	if e.isImageImport() {
		return request.ImagesToPDF
	}
	if _, ok := e.tool.ImageExportKind(); ok {
		return request.PDFToImages
	}
	if _, ok := e.tool.TextExportKind(); ok {
		return request.PDFToText
	}
	return e.tool
}

type metadataEdit struct {
	mode string
	text string
}

type toolOptions struct {
	lossless, forceOCR                    bool
	watermark                             request.Watermark
	numbers                               request.Numbers
	crop                                  request.Margins
	metadata                              [4]metadataEdit
	importImg                             request.ImageImport
	exportImg                             request.ImageExport
	password, confirmPassword             string
	sheet                                 string
	layout                                request.Layout
	regionKind, note, search, ocrLanguage string
}

func defaultToolOptions() toolOptions {
	return toolOptions{
		watermark:  request.Watermark{Position: "c", Rotation: 45, Opacity: 30, Size: 60},
		numbers:    request.Numbers{Position: "bc", Start: 1},
		importImg:  request.ImageImport{Paper: "A4", Margin: 10},
		exportImg:  request.ImageExport{Kind: "png", DPI: 150},
		layout:     request.Layout{Paper: "A4", Width: 210, Height: 297, PerSheet: 2},
		regionKind: "note", ocrLanguage: "chi_sim+eng",
	}
}

func (e *editor) hasToolSettings() bool {
	switch e.settingsTool() {
	case request.CompressPDF, request.WatermarkPDF, request.NumberPDF, request.CropPDF, request.MetadataPDF, request.ImagesToPDF, request.PDFToImages,
		request.ProtectPDF, request.UnlockPDF, request.EmbeddedImages, request.PDFToText, request.SearchPDF, request.InvoiceToExcel, request.ResizePDF,
		request.NUpPDF, request.BookletPDF, request.HalvePDF, request.FillPDF, request.AnnotatePDF, request.RedactPDF, request.OCRPDF, request.PDFToExcel:
		return true
	}
	return false
}

func (e *editor) supportsPageTargets() bool {
	switch e.tool {
	case request.CropPDF, request.NumberPDF, request.WatermarkPDF, request.ResizePDF, request.HalvePDF, request.EmbeddedImages, request.OCRPDF, request.PDFToExcel:
		return true
	}
	return false
}

func (e *editor) toolOptionsReady() bool {
	o := e.options.Get()
	switch e.tool {
	case request.ProtectPDF:
		return o.password != "" && o.password == o.confirmPassword
	case request.UnlockPDF:
		return true
	case request.FillPDF:
		return len(e.fields.Get()) > 0
	case request.AnnotatePDF, request.RedactPDF:
		return len(e.regions.Get()) > 0
	case request.WatermarkPDF:
		if o.watermark.Image {
			return e.watermarkFile.Get().Name != ""
		}
		return strings.TrimSpace(o.watermark.Text) != ""
	case request.MetadataPDF:
		changed := false
		for _, field := range o.metadata {
			if field.mode == "set" && strings.TrimSpace(field.text) == "" {
				return false
			}
			changed = changed || field.mode != ""
		}
		return changed
	case request.CropPDF:
		return o.crop != (request.Margins{})
	}
	return true
}

func (e *editor) applyToolOptions(task *request.Task) {
	o := e.options.GetUntracked()
	switch e.settingsTool() {
	case request.ProtectPDF, request.UnlockPDF:
		task.Password = o.password
	case request.ResizePDF, request.NUpPDF, request.BookletPDF, request.HalvePDF:
		task.Layout = &o.layout
	case request.FillPDF:
		task.Fields = e.fields.GetUntracked()
	case request.AnnotatePDF, request.RedactPDF:
		task.Regions = e.regions.GetUntracked()
	case request.PDFToExcel:
		task.Regions = e.regions.GetUntracked()
		task.ForceOCR = o.forceOCR
		fallthrough
	case request.OCRPDF:
		task.OCRLanguage = o.ocrLanguage
	case request.InvoiceToExcel:
		task.OCRLanguage = o.ocrLanguage
	case request.CompressPDF:
		task.Lossless = o.lossless
	case request.WatermarkPDF:
		task.Watermark = &o.watermark
	case request.NumberPDF:
		task.Numbers = &o.numbers
	case request.CropPDF:
		task.Crop = &o.crop
	case request.MetadataPDF:
		metadata := request.Metadata{}
		fields := []**string{&metadata.Title, &metadata.Author, &metadata.Subject, &metadata.Keywords}
		for i, field := range o.metadata {
			switch {
			case field.mode == "clear":
				empty := ""
				*fields[i] = &empty
			case field.mode == "set" && strings.TrimSpace(field.text) != "":
				*fields[i] = &field.text
			}
		}
		task.Metadata = &metadata
	case request.ImagesToPDF:
		task.Import = &o.importImg
	case request.PDFToImages:
		if kind, _ := e.tool.ImageExportKind(); kind != "" {
			o.exportImg.Kind = kind
		}
		task.Export = &o.exportImg
	}
}

func (e *editor) updateOptions(change func(*toolOptions)) {
	if e.active.GetUntracked() != idle {
		return
	}
	next := e.options.GetUntracked()
	change(&next)
	if next != e.options.GetUntracked() {
		e.clearResult()
		e.options.Set(next)
	}
}

func fixedLabel(text string) message {
	return func(*core.Scope) string { return text }
}

func option[T comparable](value T, label message) toolChoice[T] {
	return toolChoice[T]{value, label}
}

type toolChoice[T comparable] struct {
	value T
	label message
}

func toolSelect[T comparable](e *editor, id string, label message, get func(toolOptions) T, set func(*toolOptions, T), choices ...toolChoice[T]) core.Node {
	control := ui.Select[T]{
		TestID: id, LabelFunc: func() string { return label(e.cx) },
		Style: core.Style{Width: core.Pct(100)}, Disabled: func() bool { return e.active.Get() != idle },
		Value:    func() T { return get(e.options.Get()) },
		OnChange: func(value T) { e.updateOptions(func(o *toolOptions) { set(o, value) }) },
		OptionsFunc: func() []ui.Option[T] {
			options := make([]ui.Option[T], 0, len(choices))
			for _, choice := range choices {
				options = append(options, ui.Option[T]{Value: choice.value, Label: choice.label(e.cx)})
			}
			return options
		},
	}
	return e.labeled(label, control)
}

func (e *editor) labeled(label message, control core.Node) core.Node {
	return core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
		core.Text{ContentFunc: func() string { return label(e.cx) }, Style: core.Style{FontWeight: core.FontWeightMedium, FontSize: 13}},
		control,
	}}
}

func toolNumber[T int | float64](e *editor, id string, label message, lo, hi, step float64, get func(toolOptions) T, set func(*toolOptions, T)) core.Node {
	return e.labeled(label, ui.NumberInput{
		TestID: id, LabelFunc: func() string { return label(e.cx) },
		Style: core.Style{Width: core.Pct(100)}, Disabled: func() bool { return e.active.Get() != idle },
		Min: lo, Max: hi, Step: step, Value: func() float64 { return float64(get(e.options.Get())) },
		OnChange: func(value float64) { e.updateOptions(func(o *toolOptions) { set(o, T(value)) }) },
	})
}

func (e *editor) optionText(id string, label message, maxLength int, get func(toolOptions) string, set func(*toolOptions, string)) core.Node {
	return e.labeled(label, ui.Input{
		TestID: id, LabelFunc: func() string { return label(e.cx) }, MaxLength: maxLength,
		Style: core.Style{Width: core.Pct(100)}, Disabled: func() bool { return e.active.Get() != idle },
		Value:    func() string { return get(e.options.Get()) },
		OnChange: func(value string) { e.updateOptions(func(o *toolOptions) { set(o, value) }) },
	})
}

func (e *editor) toolSettings() core.Node {
	var fields []core.Node
	switch e.settingsTool() {
	case request.CompressPDF:
		fields = append(fields, toolSelect(e, "compression-mode", locales.CompressMode,
			func(o toolOptions) bool { return o.lossless }, func(o *toolOptions, v bool) { o.lossless = v },
			option(false, locales.Balanced), option(true, locales.Lossless)))
	case request.WatermarkPDF:
		fields = append(fields, e.watermarkSettings()...)
	case request.NumberPDF:
		fields = append(fields,
			toolSelect(e, "number-position", locales.ToolPosition,
				func(o toolOptions) string { return o.numbers.Position }, func(o *toolOptions, v string) { o.numbers.Position = v },
				option("bl", locales.PositionBL), option("bc", locales.PositionBC), option("br", locales.PositionBR)),
			toolNumber(e, "number-start", locales.NumberStart, 1, 999999, 1,
				func(o toolOptions) int { return o.numbers.Start }, func(o *toolOptions, v int) { o.numbers.Start = v }),
			toolSelect(e, "number-format", locales.NumberFormat,
				func(o toolOptions) bool { return o.numbers.Total }, func(o *toolOptions, v bool) { o.numbers.Total = v },
				option(false, fixedLabel("1")), option(true, fixedLabel("1 / 10"))))
	case request.CropPDF:
		fields = append(fields,
			toolNumber(e, "crop-top", locales.CropTop, 0, 5000, 0.1,
				func(o toolOptions) float64 { return o.crop.Top }, func(o *toolOptions, v float64) { o.crop.Top = v }),
			toolNumber(e, "crop-right", locales.CropRight, 0, 5000, 0.1,
				func(o toolOptions) float64 { return o.crop.Right }, func(o *toolOptions, v float64) { o.crop.Right = v }),
			toolNumber(e, "crop-bottom", locales.CropBottom, 0, 5000, 0.1,
				func(o toolOptions) float64 { return o.crop.Bottom }, func(o *toolOptions, v float64) { o.crop.Bottom = v }),
			toolNumber(e, "crop-left", locales.CropLeft, 0, 5000, 0.1,
				func(o toolOptions) float64 { return o.crop.Left }, func(o *toolOptions, v float64) { o.crop.Left = v }),
			core.Text{Class: mutedClass, ContentFunc: func() string { return locales.CropNote(e.cx) }})
	case request.MetadataPDF:
		fields = append(fields, e.informationPanel(), heading(e.cx, locales.MetadataTitle, 2))
		fields = append(fields, e.metadataSettings()...)
	case request.PDFToText:
		if e.tool != request.PDFToText {
			fields = append(fields, e.utilityHint(locales.ExportTextDocumentDescription))
		}
	case request.ImagesToPDF:
		fields = append(fields,
			toolSelect(e, "paper-size", locales.PaperSize,
				func(o toolOptions) string { return o.importImg.Paper }, func(o *toolOptions, v string) { o.importImg.Paper = v },
				option("A4", fixedLabel("A4")), option("Letter", fixedLabel("Letter"))),
			toolNumber(e, "paper-margin", locales.PaperMargin, 0, 100, 0.1,
				func(o toolOptions) float64 { return o.importImg.Margin }, func(o *toolOptions, v float64) { o.importImg.Margin = v }))
	case request.PDFToImages:
		if kind, _ := e.tool.ImageExportKind(); kind == "" {
			fields = append(fields, toolSelect(e, "image-format", locales.ImageFormat,
				func(o toolOptions) string { return o.exportImg.Kind }, func(o *toolOptions, v string) { o.exportImg.Kind = v },
				option("png", fixedLabel("PNG")), option("jpeg", fixedLabel("JPEG")), option("tiff", fixedLabel("TIFF"))))
		}
		fields = append(fields,
			toolSelect(e, "image-dpi", locales.ImageDPI,
				func(o toolOptions) int { return o.exportImg.DPI }, func(o *toolOptions, v int) { o.exportImg.DPI = v },
				option(72, fixedLabel("72 DPI")), option(150, fixedLabel("150 DPI")), option(300, fixedLabel("300 DPI"))))
	default:
		fields = append(fields, e.utilitySettings()...)
	}
	if e.supportsPageTargets() {
		fields = append(fields, core.Text{Class: mutedClass, Role: core.RoleStatus, ContentFunc: func() string {
			if count := len(e.selected.Get()); count > 0 {
				return locales.PageSelected(e.cx, count)
			}
			return locales.AllPagesDefault(e.cx)
		}})
	}
	return core.View{Style: core.Style{Gap: 10}, Children: fields}
}

func (e *editor) watermarkSettings() []core.Node {
	return []core.Node{
		toolSelect(e, "watermark-kind", locales.WatermarkType,
			func(o toolOptions) bool { return o.watermark.Image }, func(o *toolOptions, v bool) { o.watermark.Image = v },
			option(false, locales.TextType), option(true, locales.ImageType)),
		core.Show{When: func() bool { return e.options.Get().watermark.Image }, Then: func(_ *core.Scope) core.Node {
			return core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
				e.editButton(locales.WatermarkImage, e.pickWatermark),
				core.Text{ContentFunc: func() string { return e.watermarkFile.Get().Name }},
				statusText(e.cx, e.fileStatus),
			}}
		}, Else: func(_ *core.Scope) core.Node {
			return e.optionText("watermark-text", locales.WatermarkText, 100,
				func(o toolOptions) string { return o.watermark.Text }, func(o *toolOptions, v string) { o.watermark.Text = v })
		}},
		toolSelect(e, "watermark-position", locales.ToolPosition,
			func(o toolOptions) string { return o.watermark.Position }, func(o *toolOptions, v string) { o.watermark.Position = v },
			option("c", locales.PositionCenter), option("tl", locales.PositionTL), option("tr", locales.PositionTR),
			option("bl", locales.PositionBL), option("br", locales.PositionBR)),
		toolNumber(e, "watermark-rotation", locales.WatermarkAngle, -180, 180, 1,
			func(o toolOptions) int { return o.watermark.Rotation }, func(o *toolOptions, v int) { o.watermark.Rotation = v }),
		toolNumber(e, "watermark-opacity", locales.WatermarkOpacity, 1, 100, 1,
			func(o toolOptions) int { return o.watermark.Opacity }, func(o *toolOptions, v int) { o.watermark.Opacity = v }),
		toolNumber(e, "watermark-size", locales.WatermarkSize, 5, 100, 1,
			func(o toolOptions) int { return o.watermark.Size }, func(o *toolOptions, v int) { o.watermark.Size = v }),
	}
}

func (e *editor) pickWatermark() {
	if e.active.GetUntracked() != idle {
		return
	}
	e.active.Set(picking)
	e.fileStatus.Set(nil)
	e.cx.PickFiles(core.PickFilesOptions{Limit: 1, Types: imageFileTypes}, func(files []core.File, err error) {
		if e.lifetime.Err() != nil {
			release(files)
			return
		}
		e.active.Set(idle)
		if err != nil {
			release(files)
			e.fileStatus.Set(locales.PickFailed)
			return
		}
		if len(files) == 0 {
			return
		}
		release([]core.File{e.watermarkFile.GetUntracked()})
		release(files[1:])
		e.watermarkFile.Set(files[0])
		e.clearResult()
	})
}

func (e *editor) metadataSettings() []core.Node {
	var fields []core.Node
	for i, label := range []message{locales.MetaTitle, locales.MetaAuthor, locales.MetaSubject, locales.MetaKeywords} {
		id := []string{"title", "author", "subject", "keywords"}[i]
		fields = append(fields,
			toolSelect(e, "meta-"+id, label,
				func(o toolOptions) string { return o.metadata[i].mode }, func(o *toolOptions, v string) { o.metadata[i].mode = v },
				option("", locales.MetaKeep), option("set", locales.MetaSet), option("clear", locales.MetaClear)),
			core.Show{When: func() bool { return e.options.Get().metadata[i].mode == "set" }, Then: func(_ *core.Scope) core.Node {
				return e.optionText("meta-"+id+"-value", label, 1024,
					func(o toolOptions) string { return o.metadata[i].text }, func(o *toolOptions, v string) { o.metadata[i].text = v })
			}},
		)
	}
	return fields
}

func (e *editor) imageWorkspace(compact bool) core.Node {
	queue := e.fileQueue(compact, nil)
	if compact {
		settings := core.View{Style: core.Style{Padding: core.All(12)}, Children: []core.Node{e.toolSettings()}}
		return core.View{Style: fill, Children: []core.Node{settings, queue, e.resultControls(true)}}
	}
	panel := core.Scroll{Style: fill.Merge(core.Style{Padding: core.All(16)}), Children: []core.Node{
		core.View{Style: core.Style{Gap: 14, MaxWidth: core.Pt(400)}, Children: []core.Node{
			core.Text{Class: mutedClass, ContentFunc: func() string { return locales.ImageOrder(e.cx) }},
			e.toolSettings(), e.resultControls(false),
		}},
	}}
	return core.View{Style: fill.Merge(core.Style{Direction: core.Row}), Children: []core.Node{queue, panel}}
}

func downloadName(name string, original bool, files []core.File) string {
	if original && len(files) > 0 && files[0].Name != "" {
		return files[0].Name
	}
	return name
}

func (out *output) compressionStatus() message {
	size := func(bytes int64) string {
		if bytes < 1024 {
			return fmt.Sprintf("%d B", bytes)
		}
		if bytes < 1024*1024 {
			return fmt.Sprintf("%.1f KiB", float64(bytes)/1024)
		}
		return fmt.Sprintf("%.1f MiB", float64(bytes)/(1024*1024))
	}
	if out.originalUsed {
		return func(cx *core.Scope) string { return locales.CompressionOriginal(cx, size(out.originalBytes)) }
	}
	percent := fmt.Sprintf("%.1f", 100*float64(out.originalBytes-out.outputBytes)/float64(out.originalBytes))
	return func(cx *core.Scope) string {
		return locales.CompressionSizes(cx, size(out.originalBytes), size(out.outputBytes), percent)
	}
}
