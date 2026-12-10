//go:build !mygo_noinspector

package reactive

// DisposedMemoDiagnostics enables the optional disposed-memo reports.
const DisposedMemoDiagnostics = true

const memoReadFlags = dirty | disposed
