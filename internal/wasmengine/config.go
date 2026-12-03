package wasmengine

import (
	"context"
	"runtime"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/experimental"
)

// CompilationContext bounds native compilation work on the foreground device.
func CompilationContext(ctx context.Context) context.Context {
	return experimental.WithCompilationWorkers(ctx, min(4, runtime.GOMAXPROCS(0)))
}

// CachedConfig gives each embedded engine its own cache. Guest instances and
// their cancellation contexts remain independent.
func CachedConfig(fallback wazero.RuntimeConfig) wazero.RuntimeConfig {
	config, cache := platformConfig(fallback)
	return config.WithCompilationCache(cache)
}
