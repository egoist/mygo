//go:build mygo_host || (!(darwin && !ios) && !(linux && !android && (amd64 || arm64)) && !(windows && (amd64 || arm64)))

package mygo

func linkNotificationImages() {}
