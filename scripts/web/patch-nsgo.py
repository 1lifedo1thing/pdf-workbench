"""Backport Canvas repaint on resume to the staged NSGo source."""

import sys
from pathlib import Path


env = Path(sys.argv[1]) / "internal/platform/web/env.go"
source = env.read_text()
hook = '\ts.doc.Call("addEventListener", "visibilitychange", displayChanged)\n'
if source.count(hook) != 1:
    raise SystemExit("NSGo's Web lifecycle hook changed; review the canvas recovery patch")

env.write_text(source.replace(hook, hook + "\ts.watchCanvasRecovery()\n") + """

// watchCanvasRecovery replays the framework's retained drawings after a browser
// may have discarded the backing stores. Listen for later context restores too.
func (s *surface) watchCanvasRecovery() {
	waiting := false
	frame := js.FuncOf(func(js.Value, []js.Value) any {
		waiting = false
		if s.doc.Get("visibilityState").String() == "visible" {
			ch := canvases.Load()
			for _, v := range s.views {
				if v == nil {
					continue
				}
				if v.kind == driver.KindCanvas && ch != nil {
					ch.paint(s, v)
				}
				if im := v.image; im != nil {
					for _, bitmap := range []*pixelCanvas{im.source.bitmap, im.placeholder.bitmap} {
						if bitmap != nil && bitmap.data.Truthy() {
							bitmap.ctx.Call("putImageData", bitmap.data, 0, 0)
						}
					}
				}
			}
		}
		return nil
	})
	schedule := func() {
		if !waiting && s.doc.Get("visibilityState").String() == "visible" {
			waiting = true
			js.Global().Call("requestAnimationFrame", frame)
		}
	}
	s.doc.Call("addEventListener", "visibilitychange", js.FuncOf(func(js.Value, []js.Value) any {
		schedule()
		return nil
	}))
	js.Global().Call("addEventListener", "pageshow", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if args[0].Get("persisted").Bool() {
			schedule()
		}
		return nil
	}))
	s.doc.Call("addEventListener", "contextrestored", js.FuncOf(func(_ js.Value, args []js.Value) any {
		canvas := args[0].Get("target")
		if canvas.Get("nodeName").String() == "CANVAS" && s.host.Call("contains", canvas).Bool() {
			schedule()
		}
		return nil
	}), true)
}
""")
