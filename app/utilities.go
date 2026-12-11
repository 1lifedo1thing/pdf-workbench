package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/request"
)

func (e *editor) standaloneUtility() bool {
	return e.tool == request.ProtectPDF || e.tool == request.UnlockPDF || e.tool == request.InfoPDF || e.tool == request.InvoiceToExcel || e.isConversion()
}

func (e *editor) utilityWorkspace(compact bool) core.Node {
	content := []core.Node{e.toolSettings()}
	if e.tool == request.InfoPDF {
		content = []core.Node{e.informationPanel()}
	} else if !compact {
		content = append(content, e.resultControls(false))
	}
	widgets := []core.Node{
		e.documentFile(compact),
		core.Scroll{Style: fill.Merge(core.Style{Padding: core.All(16)}), Children: []core.Node{
			core.View{Style: core.Style{Gap: 14, MaxWidth: core.Pt(520)}, Children: content},
		}},
	}
	if compact && e.tool != request.InfoPDF {
		widgets = append(widgets, e.resultControls(true))
	}
	return core.View{Style: fill, Children: widgets}
}

func (e *editor) utilitySettings() []core.Node {
	switch e.tool {
	case request.ProtectPDF, request.UnlockPDF:
		fields := []core.Node{e.passwordField("pdf-password", locales.PdfPassword, false)}
		if e.tool == request.ProtectPDF {
			fields = append(fields, e.passwordField("confirm-password", locales.ConfirmPassword, true))
		}
		return fields
	case request.ResizePDF:
		paper := toolSelect(e, "resize-paper", locales.PaperSize,
			func(o toolOptions) string { return o.layout.Paper }, func(o *toolOptions, v string) { o.layout.Paper = v },
			option("A4", fixedLabel("A4")), option("Letter", fixedLabel("Letter")), option("custom", locales.CustomSize))
		custom := core.Show{When: func() bool { return e.options.Get().layout.Paper == "custom" }, Then: func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Gap: 8}, Children: []core.Node{
				toolNumber(e, "resize-width", locales.PageWidth, 10, 1500, 0.1,
					func(o toolOptions) float64 { return o.layout.Width }, func(o *toolOptions, v float64) { o.layout.Width = v }),
				toolNumber(e, "resize-height", locales.PageHeight, 10, 1500, 0.1,
					func(o toolOptions) float64 { return o.layout.Height }, func(o *toolOptions, v float64) { o.layout.Height = v }),
			}}
		}}
		return []core.Node{paper, custom}
	case request.NUpPDF:
		return []core.Node{toolSelect(e, "pages-per-sheet-count", locales.NUpTitle,
			func(o toolOptions) int { return o.layout.PerSheet }, func(o *toolOptions, v int) { o.layout.PerSheet = v },
			option(2, fixedLabel("2")), option(4, fixedLabel("4")))}
	case request.BookletPDF:
		return []core.Node{e.utilityHint(locales.BookletGuide)}
	case request.HalvePDF:
		return []core.Node{toolSelect(e, "halve-direction", locales.SplitDirection,
			func(o toolOptions) bool { return o.layout.Vertical }, func(o *toolOptions, v bool) { o.layout.Vertical = v },
			option(false, locales.LeftRight), option(true, locales.TopBottom))}
	case request.FillPDF:
		return []core.Node{e.formPanel()}
	case request.SearchPDF:
		return []core.Node{e.searchPanel(nil)}
	case request.InvoiceToExcel:
		return []core.Node{e.utilityHint(locales.InvoiceInputHint), e.ocrLanguageControl()}
	case request.AnnotatePDF, request.RedactPDF:
		return e.regionSettings()
	case request.PDFToExcel:
		controls := []core.Node{
			e.utilityHint(locales.ExcelTargetHint),
			toolSelect(e, "excel-ocr-mode", locales.ExcelOCRMode,
				func(o toolOptions) bool { return o.forceOCR }, func(o *toolOptions, v bool) { o.forceOCR = v },
				option(false, locales.ExcelAutoOCR), option(true, locales.ExcelForceOCR)),
		}
		return append(append(controls, e.regionSettings()...), e.ocrLanguageControl())
	case request.OCRPDF:
		return []core.Node{e.ocrLanguageControl(),
			e.utilityHint(locales.OcrDefaultPages)}
	}
	return nil
}

func (e *editor) ocrLanguageControl() core.Node {
	return toolSelect(e, "ocr-language", locales.RecognitionLanguage,
		func(o toolOptions) string { return o.ocrLanguage }, func(o *toolOptions, v string) { o.ocrLanguage = v },
		option("chi_sim+eng", locales.MixedLanguages), option("chi_sim", locales.SimplifiedChinese), option("eng", locales.EnglishLanguage))
}

func (e *editor) passwordField(id string, label message, confirm bool) core.Node {
	return e.labeled(label, ui.Input{
		TestID: id, LabelFunc: func() string { return label(e.cx) }, Masked: true, MaxLength: 127,
		Style: core.Style{Width: core.Pct(100)}, Disabled: func() bool { return e.active.Get() != idle },
		Value: func() string {
			o := e.options.Get()
			if confirm {
				return o.confirmPassword
			}
			return o.password
		},
		OnChange: func(value string) {
			e.updateOptions(func(o *toolOptions) {
				if confirm {
					o.confirmPassword = value
				} else {
					o.password = value
				}
			})
		},
	})
}

func (e *editor) utilityHint(text message) core.Text {
	return core.Text{Class: mutedClass, ContentFunc: func() string { return text(e.cx) }}
}

func (e *editor) analysisPanel(content func(*core.Scope, analysisData) core.Node) core.Node {
	return core.Dynamic(func(view *core.Scope) core.Node {
		value := e.analysis.Get()
		if value.loading {
			return e.utilityHint(locales.ReadingPDF)
		}
		if value.err != nil {
			return e.utilityHint(value.err)
		}
		return content(view, value)
	})
}

func (e *editor) informationPanel() core.Node {
	return e.analysisPanel(func(_ *core.Scope, data analysisData) core.Node {
		info := data.info
		if info == nil {
			return nil
		}
		security := locales.NotEncryptedPDF(e.cx)
		if info.Encrypted {
			security = locales.EncryptedPDF(e.cx)
		}
		values := []struct {
			label message
			value string
		}{
			{locales.PdfVersion, info.Version}, {locales.DocumentSecurity, security},
			{locales.PagePaneHeading, fmt.Sprint(info.PageCount)}, {locales.PaperSize, strings.Join(info.Sizes, "\n")},
			{locales.DocumentFonts, strings.Join(info.Fonts, ", ")},
			{locales.MetaTitle, info.Title}, {locales.MetaAuthor, info.Author}, {locales.MetaSubject, info.Subject},
			{locales.MetaKeywords, info.Keywords}, {locales.DocumentCreator, info.Creator}, {locales.DocumentProducer, info.Producer},
		}
		var rows []core.Node
		for _, row := range values {
			if row.value == "" || (row.label(e.cx) == locales.PagePaneHeading(e.cx) && info.PageCount == 0) {
				continue
			}
			rows = append(rows, e.labeled(row.label, core.Text{Content: row.value, Class: mutedClass}))
		}
		return core.View{Style: core.Style{Gap: 8}, Children: rows}
	})
}

func (e *editor) formPanel() core.Node {
	return e.analysisPanel(func(_ *core.Scope, data analysisData) core.Node {
		rows := make([]core.Node, 0, len(data.fields))
		for _, field := range data.fields {
			value := func() string {
				if edit, ok := e.fields.Get()[field.ID]; ok {
					return edit
				}
				return field.Value
			}
			set := func(next string) {
				if e.active.GetUntracked() != idle {
					return
				}
				values := maps.Clone(e.fields.GetUntracked())
				if values == nil {
					values = make(map[string]string)
				}
				if next == field.Value {
					delete(values, field.ID)
				} else {
					values[field.ID] = next
				}
				e.clearResult()
				e.fields.Set(values)
			}
			label := fixedLabel(field.Name)
			disabled := func() bool { return e.active.Get() != idle || field.Locked }
			var control core.Node
			switch field.Kind {
			case "text":
				control = ui.Input{Label: field.Name, Value: value, OnChange: set, Disabled: disabled, Style: core.Style{Width: core.Pct(100)}}
			case "checkbox":
				control = ui.Checkbox{Label: field.Name, Checked: func() bool { return value() == "true" },
					OnChange: func(v bool) { set(fmt.Sprint(v)) }, Disabled: disabled}
			case "choice":
				options := make([]ui.Option[string], 0, len(field.Options))
				for _, item := range field.Options {
					options = append(options, ui.Option[string]{Label: item, Value: item})
				}
				control = ui.Select[string]{Label: field.Name, Value: value, OnChange: set, Options: options, Disabled: disabled, Style: core.Style{Width: core.Pct(100)}}
			default:
				control = e.utilityHint(locales.UnsupportedFormField)
			}
			rows = append(rows, e.labeled(label, control))
		}
		return core.View{Style: core.Style{Gap: 8}, Children: rows}
	})
}

type searchHit struct {
	document indexedSearchPDF
	page     int
	snippet  string
}

func searchDocuments(docs []indexedSearchPDF, queryText string, anyMode bool, maxHits int) []searchHit {
	query := parseSearchQuery(queryText)
	if len(query.include) == 0 || maxHits <= 0 {
		return nil
	}
	query.include = deduplicateTerms(query.include)
	query.exclude = deduplicateTerms(query.exclude)
	var matches []searchHit
	for _, doc := range docs {
		for i, page := range doc.Pages {
			if page == "" {
				continue
			}
			folded := strings.Map(unicode.ToLower, page)
			positions := make([]int, 0, len(query.include))
			matched, excluded := 0, false
			for _, term := range query.include {
				if offset := strings.Index(folded, term); offset >= 0 {
					matched++
					positions = append(positions, offset)
				} else if !anyMode {
					break
				}
			}
			if anyMode && matched == 0 || !anyMode && matched != len(query.include) {
				continue
			}
			for _, term := range query.exclude {
				if strings.Contains(folded, term) {
					excluded = true
					break
				}
			}
			if excluded {
				continue
			}
			slices.Sort(positions)
			start := utf8.RuneCountInString(folded[:positions[0]])
			runes := []rune(page)
			left, right := max(0, start-28), min(len(runes), start+40)
			matches = append(matches, searchHit{document: doc, page: i + 1,
				snippet: strings.Join(strings.Fields(string(runes[left:right])), " ")})
			if len(matches) >= maxHits {
				return matches
			}
		}
	}
	return matches
}

func deduplicateTerms(terms []string) []string {
	seen := make(map[string]bool, len(terms))
	unique := terms[:0]
	for _, term := range terms {
		if !seen[term] {
			seen[term] = true
			unique = append(unique, term)
		}
	}
	return unique
}

func (e *editor) searchPanel(openPreview func()) core.Node {
	const maxHits = 200
	return e.analysisPanel(func(view *core.Scope, data analysisData) core.Node {
		if len(data.search) == 0 {
			return nil
		}
		hits := core.NewSignalFunc[[]searchHit](view, nil, nil)
		searched := core.NewSignal(view, false)
		anyMode := core.NewSignal(view, false)
		run := func() {
			query := e.options.GetUntracked().search
			hits.Set(searchDocuments(data.search, query, anyMode.GetUntracked(), maxHits))
			searched.Set(true)
		}
		field := ui.Input{TestID: "search-query", PlaceholderFunc: func() string { return locales.SearchPDFTitle(e.cx) },
			Value: func() string { return e.options.Get().search }, MaxLength: 256,
			OnChange: func(value string) { e.updateOptions(func(o *toolOptions) { o.search = value }) },
			OnSubmit: func(string) { run() }}
		return core.View{Style: core.Style{Gap: 8}, Children: []core.Node{
			field, e.editButton(locales.RunSearch, run),
			core.Dynamic(func(_ *core.Scope) core.Node {
				matches := hits.Get()
				if !searched.Get() {
					return nil
				}
				if len(matches) == 0 {
					children := []core.Node{e.utilityHint(locales.NoSearchHits)}
					if data.notice != nil {
						children = append(children, e.utilityHint(data.notice))
					}
					return core.View{Style: core.Style{Gap: 6}, Children: children}
				}
				rows := make([]core.Node, 0, len(matches)+2)
				if len(matches) == maxHits {
					rows = append(rows, e.utilityHint(locales.SearchLimit))
				}
				if data.notice != nil {
					rows = append(rows, e.utilityHint(data.notice))
				}
				for _, match := range matches {
					rows = append(rows, ui.FormRow{
						TitleFunc:  func() string { return locales.SearchResult(e.cx, match.document.Name, match.page) },
						DetailFunc: func() string { return match.snippet },
						Disabled:   func() bool { return !match.document.HasFile },
						OnPress: func() {
							if !match.document.HasFile {
								return
							}
							e.loadPreview(match.document.File, match.page)
							if openPreview != nil {
								openPreview()
							}
						},
					})
				}
				return core.View{Style: core.Style{Gap: 4}, Children: rows}
			}),
			core.View{Style: core.Style{Gap: 6}, Children: []core.Node{
				ui.Checkbox{TestID: "search-any-terms", TextFunc: func() string { return locales.SearchAnyTerms(e.cx) },
					Checked: anyMode.Get, OnChange: anyMode.Set},
				e.utilityHint(locales.SearchLibraryHint),
				button(e.cx, locales.ClearSearchIndex, true, e.clearIndexedSearch),
			}},
		}}
	})
}

func (e *editor) regionSettings() []core.Node {
	var controls []core.Node
	if e.tool == request.AnnotatePDF {
		controls = append(controls, toolSelect(e, "annotation-kind", locales.AnnotationKind,
			func(o toolOptions) string { return o.regionKind }, func(o *toolOptions, v string) { o.regionKind = v },
			option("note", locales.AnnotationNote), option("rectangle", locales.AnnotationRectangle), option("highlight", locales.AnnotationHighlight)),
			core.Show{When: func() bool { return e.options.Get().regionKind == "note" }, Then: func(*core.Scope) core.Node {
				return e.optionText("annotation-note", locales.AnnotationNote, 1000,
					func(o toolOptions) string { return o.note }, func(o *toolOptions, v string) { o.note = v })
			}})
	} else if e.tool == request.RedactPDF {
		controls = append(controls, e.utilityHint(locales.RedactionWarning))
	}
	controls = append(controls, e.utilityHint(locales.DrawRegion), core.Dynamic(func(_ *core.Scope) core.Node {
		regions := e.regions.Get()
		if len(regions) == 0 {
			return nil
		}
		rows := []core.Node{e.editButton(locales.UndoRegion, func() { e.removeRegion(len(regions) - 1) })}
		for i, region := range regions {
			page := func(cx *core.Scope) string { return locales.Page(cx, region.Page) }
			rows = append(rows, core.View{Style: actionRow, Children: []core.Node{
				e.editButton(page, func() { e.current.Set(region.Page) }),
				e.editButton(locales.Remove, func() { e.removeRegion(i) }),
			}})
		}
		return core.View{Style: core.Style{Gap: 4}, Children: rows}
	}))
	return controls
}

func (e *editor) removeRegion(index int) {
	if e.active.GetUntracked() != idle {
		return
	}
	regions := e.regions.GetUntracked()
	if index >= 0 && index < len(regions) {
		e.clearResult()
		e.regions.Set(slices.Delete(slices.Clone(regions), index, index+1))
	}
}
