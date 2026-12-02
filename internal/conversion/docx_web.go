//go:build js && wasm

package conversion

func openWordFont(_ []byte) (string, func(), error) {
	// The conversion worker exposes the bundled bytes at this read-only path.
	return "/pdf-workbench-font.ttf", func() {}, nil
}
