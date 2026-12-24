//go:build windows || ((darwin || linux) && !android && !arm64 && !amd64)

package native

import "github.com/ebitengine/purego"

const leafArgs = 6

// callC calls fn with a.
func callC(fn uintptr, a [leafArgs]uintptr) uintptr {
	r, _, _ := purego.SyscallN(fn, a[:]...)
	return r
}

// newCallback returns the C function that calls fromHost.
func newCallback() uintptr { return purego.NewCallback(fromHost) }
