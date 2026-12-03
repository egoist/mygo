//go:build darwin || windows || (freebsd && cgo) || (netbsd && cgo) || (linux && !android && !(amd64 || arm64))

package gl

import "errors"

func load() error {
	loadOnce.Do(func() {
		if h := hostCtx.Load(); h != nil {
			errLoad = h.load()
			return
		}
		errLoad = errors.New("gl: GLES context was not installed")
	})
	return errLoad
}

func currentContext() uintptr {
	if h := hostCtx.Load(); h != nil {
		return h.currentContext()
	}
	return 0
}

func contextVersion() (int32, bool) {
	if h := hostCtx.Load(); h != nil {
		return h.contextVersion()
	}
	return 0, true
}

func hasExtension(name string) bool {
	if h := hostCtx.Load(); h != nil {
		return h.hasExtension(name)
	}
	return false
}

func hasContext() bool {
	if h := hostCtx.Load(); h != nil {
		return h.hasContext()
	}
	return false
}
