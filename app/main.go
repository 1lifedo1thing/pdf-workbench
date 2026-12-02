package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/catalog"
	"pdfworkbench/internal/document/limits"
)

type output struct {
	save    core.SaveOptions
	cleanup func()
}

func (out *output) discard() {
	if out != nil && out.cleanup != nil {
		out.cleanup()
	}
}

type action int

const (
	idle action = iota
	picking
	merging
	saving
)

func Root(cx *core.Scope) core.Node {
	chooseLanguage := prepareLanguage(cx)
	lifetime := cx.Context()
	cache := cx.CacheDir()
	files := core.NewSignalFunc(cx, []core.File(nil), nil)
	status := core.NewSignalFunc[message](cx, locales.ChooseFiles, nil)
	active := core.NewSignal(cx, idle)
	var result *output
	var cancelJob context.CancelFunc

	offline := core.NewSignalFunc[message](cx, nil, nil)
	prepareOffline(cx, offline.Set)
	cx.Cleanup(func() {
		if cancelJob != nil {
			cancelJob()
		}
		result.discard()
		release(files.GetUntracked())
	})

	updateFiles := func(next []core.File) {
		result.discard()
		result = nil
		files.Set(next)
		if len(next) < limits.MinFiles {
			status.Set(locales.ChooseFiles)
		} else {
			status.Set(locales.OrderFiles)
		}
	}

	tools := catalog.Available()
	return core.Dynamic(func(_ *core.Scope) core.Node {
		selected := files.Get()
		state := active.Get()
		nodes := []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 12},
				Children: []core.Node{
					core.Text{Content: locales.AppName(cx), Style: core.Style{FontSize: 28, FontWeight: core.FontWeightBold, FlexGrow: 1}},
					languageButton(cx, chooseLanguage),
				},
			},
		}
		for _, tool := range tools {
			title := tool.Name
			if tool.ID == "merge-pdf" {
				title = locales.MergeTitle(cx)
			}
			nodes = append(nodes, core.Text{Content: title, Style: core.Style{FontSize: 20}})
		}
		if text := offline.Get(); text != nil {
			nodes = append(nodes, core.Text{Content: text(cx)})
		}
		nodes = append(nodes, core.Text{ContentFunc: func() string { return status.Get()(cx) }})

		if state == idle {
			nodes = append(nodes, ui.Button{Text: locales.AddPDF(cx), OnPress: func() {
				active.Set(picking)
				// Request one extra selection so we can report a count error.
				cx.PickFiles(core.PickFilesOptions{Multiple: true, Limit: limits.MaxFiles + 1, Types: []string{"application/pdf", ".pdf"}}, func(picked []core.File, err error) {
					if lifetime.Err() != nil {
						release(picked)
						return
					}
					active.Set(idle)
					if err != nil {
						status.Set(locales.PickFailed)
						return
					}
					if len(picked) == 0 {
						return
					}
					next := append(slices.Clone(selected), picked...)
					if err := checkSelection(next); err != nil {
						release(picked)
						status.Set(failureMessage(err))
						return
					}
					updateFiles(next)
				})
			}})
		}

		for i, file := range selected {
			row := []core.Node{core.Text{Content: fmt.Sprintf("%d. %s", i+1, file.Name), Style: core.Style{FlexGrow: 1, FlexShrink: 1}}}
			if state == idle {
				if i > 0 {
					row = append(row, ui.Button{Text: locales.MoveUp(cx), Variant: ui.ButtonSecondary, OnPress: func() {
						next := slices.Clone(selected)
						next[i-1], next[i] = next[i], next[i-1]
						updateFiles(next)
					}})
				}
				row = append(row, ui.Button{Text: locales.Remove(cx), Variant: ui.ButtonSecondary, OnPress: func() {
					release(selected[i : i+1])
					updateFiles(slices.Delete(slices.Clone(selected), i, i+1))
				}})
			}
			nodes = append(nodes, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: row})
		}

		if state == merging {
			nodes = append(nodes, ui.Button{Text: locales.CancelMerge(cx), Variant: ui.ButtonSecondary, OnPress: func() {
				cancelJob()
				status.Set(locales.Cancelling)
			}})
		}
		if len(selected) >= limits.MinFiles && state == idle {
			nodes = append(nodes, ui.Button{Text: locales.MergePDF(cx), OnPress: func() {
				result.discard()
				result = nil
				job, cancel := context.WithCancel(lifetime)
				cancelJob = cancel
				active.Set(merging)
				status.Set(locales.Merging)
				go func() {
					next, err := merge(job, lifetime, cache, selected)
					cx.Post(func() {
						if job.Err() != nil {
							err = job.Err()
						}
						cancel()
						cancelJob = nil
						active.Set(idle)
						switch {
						case errors.Is(err, context.Canceled):
							next.discard()
							status.Set(locales.MergeCancelled)
						case err != nil:
							status.Set(failureMessage(err))
						default:
							result = next
							status.Set(locales.MergeComplete)
						}
					})
				}()
			}})
		}
		if result != nil && state == idle {
			nodes = append(nodes, ui.Button{Text: locales.SavePDF(cx), OnPress: func() {
				active.Set(saving)
				cx.SaveFile(result.save, func(saved bool, _ string, err error) {
					active.Set(idle)
					switch {
					case err != nil:
						status.Set(locales.SaveFailed)
					case saved:
						status.Set(locales.ExportComplete)
					}
				})
			}})
		}
		return core.Scroll{Children: []core.Node{
			core.View{Style: core.Style{Padding: core.All(24), Gap: 12, PaddingEnv: core.EnvAll(core.EnvSafeArea)}, Children: nodes},
		}}
	})
}

func checkSelection(files []core.File) error {
	if len(files) > limits.MaxFiles {
		return limits.ErrTooMany
	}
	var remaining int64 = limits.MaxBytes
	for _, file := range files {
		if file.Size > remaining {
			return limits.ErrSize
		}
		remaining -= max(file.Size, 0)
	}
	return nil
}

func main() { nsgo.Run(Root) }
