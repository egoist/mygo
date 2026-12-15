package tsxgen

import "sync"

var (
	mu      sync.RWMutex
	writers []func(path string) error
)

// Register registers a callback invoked by mygo.App.Run when MYGO_TSX_GENERATE
// is set (during `mygo generate` and `mygo dev`).
func Register(fn func(path string) error) {
	mu.Lock()
	writers = append(writers, fn)
	mu.Unlock()
}

// Write invokes the last registered TSX declaration writer (if any).
func Write(path string) error {
	mu.RLock()
	var fn func(string) error
	if len(writers) > 0 {
		fn = writers[len(writers)-1]
	}
	mu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(path)
}
