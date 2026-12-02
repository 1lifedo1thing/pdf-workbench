//go:build js && wasm

package main

import "syscall/js"

func backend(scratch string) (string, string, func(), error) {
	return js.Global().Get("location").Get("origin").String(), "", func() {}, nil
}
