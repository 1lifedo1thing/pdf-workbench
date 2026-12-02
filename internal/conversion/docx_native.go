//go:build !js

package conversion

import "os"

func openWordFont(font []byte) (string, func(), error) {
	file, err := os.CreateTemp("", "pdfworkbench-font-*.ttf")
	if err != nil {
		return "", nil, err
	}
	name := file.Name()
	cleanup := func() { os.Remove(name) }
	_, writeErr := file.Write(font)
	err = file.Close()
	if writeErr != nil {
		err = writeErr
	}
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return name, cleanup, nil
}
