//go:build android

package wasmengine

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/tetratelabs/wazero"
	"golang.org/x/sys/cpu"
	"golang.org/x/sys/unix"
)

var executableMemory = sync.OnceValue(func() bool {
	switch runtime.GOARCH {
	case "amd64":
		if !cpu.X86.HasSSE41 {
			return false
		}
	case "arm64":
	default:
		return false
	}
	page, err := unix.Mmap(-1, 0, os.Getpagesize(), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE|unix.MAP_ANON)
	if err != nil {
		return false
	}
	defer unix.Munmap(page)
	return unix.Mprotect(page, unix.PROT_READ|unix.PROT_EXEC) == nil
})

func platformConfig(fallback wazero.RuntimeConfig) (wazero.RuntimeConfig, wazero.CompilationCache) {
	// wazero's automatic platform selection omits Android. Its amd64 and arm64
	// compilers can run here when the app process can map executable memory.
	if !executableMemory() {
		return fallback, wazero.NewCompilationCache()
	}
	config := wazero.NewRuntimeConfigCompiler()
	if dir := os.Getenv("NSGO_CACHE_DIR"); dir != "" {
		if cache, err := wazero.NewCompilationCacheWithDir(filepath.Join(dir, "wasm")); err == nil {
			return config, cache
		}
	}
	return config, wazero.NewCompilationCache()
}
