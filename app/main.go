package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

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
	cx.SetTitle("PDF工作台")
	lifetime := cx.Context()
	cache := cx.CacheDir()
	files := core.NewSignalFunc(cx, []core.File(nil), nil)
	status := core.NewSignal(cx, "请选择至少两个 PDF 文件。")
	active := core.NewSignal(cx, idle)
	var result *output
	var cancelJob context.CancelFunc

	offline := core.NewSignal(cx, "")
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
			status.Set("请选择至少两个 PDF 文件。")
		} else {
			status.Set("按列表顺序合并，可上移文件调整顺序。")
		}
	}

	tools := catalog.Available()
	return core.Dynamic(func(_ *core.Scope) core.Node {
		selected := files.Get()
		state := active.Get()
		nodes := []core.Node{
			core.Text{Content: "PDF工作台", Style: core.Style{FontSize: 28, FontWeight: core.FontWeightBold}},
		}
		for _, tool := range tools {
			nodes = append(nodes, core.Text{Content: tool.Name, Style: core.Style{FontSize: 20}})
		}
		if message := offline.Get(); message != "" {
			nodes = append(nodes, core.Text{Content: message})
		}
		nodes = append(nodes, core.Text{ContentFunc: status.Get})

		if state == idle {
			nodes = append(nodes, ui.Button{Text: "添加 PDF", OnPress: func() {
				active.Set(picking)
				// Request one extra selection so we can report a count error.
				cx.PickFiles(core.PickFilesOptions{Multiple: true, Limit: limits.MaxFiles + 1, Types: []string{"application/pdf", ".pdf"}}, func(picked []core.File, err error) {
					if lifetime.Err() != nil {
						release(picked)
						return
					}
					active.Set(idle)
					if err != nil {
						status.Set(err.Error())
						return
					}
					if len(picked) == 0 {
						return
					}
					next := append(slices.Clone(selected), picked...)
					if err := checkSelection(next); err != nil {
						release(picked)
						status.Set(err.Error())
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
					row = append(row, ui.Button{Text: "上移", Variant: ui.ButtonSecondary, OnPress: func() {
						next := slices.Clone(selected)
						next[i-1], next[i] = next[i], next[i-1]
						updateFiles(next)
					}})
				}
				row = append(row, ui.Button{Text: "移除", Variant: ui.ButtonSecondary, OnPress: func() {
					release(selected[i : i+1])
					updateFiles(slices.Delete(slices.Clone(selected), i, i+1))
				}})
			}
			nodes = append(nodes, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: row})
		}

		if state == merging {
			nodes = append(nodes, ui.Button{Text: "取消合并", Variant: ui.ButtonSecondary, OnPress: func() {
				cancelJob()
				status.Set("正在取消…")
			}})
		}
		if len(selected) >= limits.MinFiles && state == idle {
			nodes = append(nodes, ui.Button{Text: "合并 PDF", OnPress: func() {
				result.discard()
				result = nil
				job, cancel := context.WithCancel(lifetime)
				cancelJob = cancel
				active.Set(merging)
				status.Set("正在合并…")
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
							status.Set("合并已取消。")
						case err != nil:
							status.Set(err.Error())
						default:
							result = next
							status.Set("合并完成，可以保存文件。")
						}
					})
				}()
			}})
		}
		if result != nil && state == idle {
			nodes = append(nodes, ui.Button{Text: "保存 PDF", OnPress: func() {
				active.Set(saving)
				cx.SaveFile(result.save, func(saved bool, _ string, err error) {
					active.Set(idle)
					switch {
					case err != nil:
						status.Set(err.Error())
					case saved:
						status.Set("文件已导出。")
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
