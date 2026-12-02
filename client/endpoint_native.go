//go:build !js

package main

import "pdfworkbench/internal/server"

func backend(scratch string) (string, string, func(), error) {
	local, err := server.StartLocal(scratch)
	if err != nil {
		return "", "", nil, err
	}
	return local.URL, local.Token, func() { local.Close() }, nil
}
