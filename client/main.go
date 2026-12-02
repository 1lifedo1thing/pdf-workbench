package main

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

func release(files []core.File) {
	for _, f := range files {
		if f.Temporary && f.Path != "" {
			os.Remove(f.Path)
		}
	}
}

func Root(cx *core.Scope) core.Node {
	cx.SetTitle("PDF工作台")
	base, token, stop, err := backend(cx.CacheDir())
	if err != nil {
		return core.Text{Content: "本地服务启动失败：" + err.Error()}
	}
	ctx, cancel := context.WithCancel(context.Background())
	files := core.NewSignalFunc(cx, []core.File(nil), nil)
	status := core.NewSignal(cx, "请选择至少两个 PDF 文件。")
	busy := core.NewSignal(cx, false)
	var result []byte
	cx.Cleanup(func() { cancel(); stop(); release(files.GetUntracked()) })
	return core.Dynamic(func(_ *core.Scope) core.Node {
		selected := files.Get()
		locked := busy.Get()
		nodes := []core.Node{
			core.Text{Content: "PDF工作台", Style: core.Style{FontSize: 28, FontWeight: core.FontWeightBold}},
			core.Text{Content: "PDF 合并", Style: core.Style{FontSize: 20}},
			core.Text{ContentFunc: status.Get},
		}
		if !locked {
			nodes = append(nodes, ui.Button{Text: "添加 PDF", OnPress: func() {
				cx.PickFiles(core.PickFilesOptions{Multiple: true, Limit: 32, Types: []string{"application/pdf", ".pdf"}}, func(picked []core.File, err error) {
					if err != nil {
						status.Set(err.Error())
						return
					}
					if len(picked) == 0 {
						return
					}
					if len(selected)+len(picked) > 32 {
						release(picked)
						status.Set("最多选择 32 个文件")
						return
					}
					result = nil
					files.Set(append(slices.Clone(selected), picked...))
					status.Set("按列表顺序合并，可上移文件调整顺序。")
				})
			}})
		}
		for i, f := range selected {
			row := []core.Node{core.Text{Content: fmt.Sprintf("%d. %s", i+1, f.Name)}}
			if !locked {
				if i > 0 {
					row = append(row, ui.Button{Text: "上移", Variant: ui.ButtonSecondary, OnPress: func() {
						next := slices.Clone(selected)
						next[i-1], next[i] = next[i], next[i-1]
						result = nil
						files.Set(next)
					}})
				}
				row = append(row, ui.Button{Text: "移除", Variant: ui.ButtonSecondary, OnPress: func() {
					release(selected[i : i+1])
					result = nil
					files.Set(slices.Delete(slices.Clone(selected), i, i+1))
				}})
			}
			nodes = append(nodes, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: row})
		}
		if len(selected) >= 2 && !locked {
			nodes = append(nodes, ui.Button{Text: "合并 PDF", OnPress: func() {
				busy.Set(true)
				status.Set("正在合并…")
				go func() {
					data, err := merge(ctx, base, token, selected)
					cx.Post(func() {
						busy.Set(false)
						if err != nil {
							status.Set(err.Error())
							return
						}
						result = data
						status.Set("合并完成，可以保存文件。")
					})
				}()
			}})
		}
		if result != nil && !locked {
			nodes = append(nodes, ui.Button{Text: "保存 PDF", OnPress: func() {
				cx.SaveFile(core.SaveOptions{Name: "merged.pdf", MIME: "application/pdf", Data: result}, func(saved bool, _ string, err error) {
					if err != nil {
						status.Set(err.Error())
					} else if saved {
						status.Set("文件已导出。")
					}
				})
			}})
		}
		return core.Scroll{Children: []core.Node{core.View{Style: core.Style{Padding: core.All(24), Gap: 12, PaddingEnv: core.EnvAll(core.EnvSafeArea)}, Children: nodes}}}
	})
}
func main() { nsgo.Run(Root) }
