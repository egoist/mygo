//go:build mygo_host || !(windows && (amd64 || arm64))

package mygo

func linkBadges() {}
