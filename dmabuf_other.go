//go:build mygo_host || !(linux && !android && (amd64 || arm64))

package mygo

func linkDMABUFProbe() {}
