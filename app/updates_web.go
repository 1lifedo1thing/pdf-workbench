//go:build js && wasm

package main

import (
	"context"
	"strings"
	"syscall/js"
)

func checkForUpdate(ctx context.Context, endpoint string, build releaseBuild) updateResult {
	bridge := js.Global().Get("pdfWorkbench")
	if bridge.IsUndefined() {
		return updateResult{state: updateFailed}
	}
	type response struct {
		status int
		body   string
	}
	result := make(chan response, 1)
	report := js.FuncOf(func(_ js.Value, args []js.Value) any {
		result <- response{status: args[0].Int(), body: args[1].String()}
		return nil
	})
	defer report.Release()
	stop := bridge.Call("checkRelease", endpoint, report)
	defer stop.Invoke()
	select {
	case <-ctx.Done():
		return updateResult{state: updateFailed}
	case res := <-result:
		return updateResponse(res.status, strings.NewReader(res.body), build)
	}
}
