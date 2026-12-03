//go:build !android

package wasmengine

import "github.com/tetratelabs/wazero"

func platformConfig(fallback wazero.RuntimeConfig) (wazero.RuntimeConfig, wazero.CompilationCache) {
	return fallback, wazero.NewCompilationCache()
}
