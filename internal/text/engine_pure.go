//go:build linux && !android && !(amd64 || arm64 || loong64)

package text

func newEngine() engine { return newGoText() }
