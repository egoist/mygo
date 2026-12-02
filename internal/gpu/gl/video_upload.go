//go:build darwin || linux || windows || (freebsd && cgo) || (netbsd && cgo)

package gl

import (
	"sync"
	"sync/atomic"
)

type videoUploadBinding struct {
	upload func(uintptr, uint32) bool
}

var videoUpload struct {
	sync.RWMutex
	current *videoUploadBinding
}

var videoUploadHook atomic.Pointer[func(uintptr) bool]

var uploadBoundElement = func(native uintptr) bool {
	videoUpload.RLock()
	b := videoUpload.current
	videoUpload.RUnlock()
	if b == nil || b.upload == nil {
		return false
	}
	var texture int32
	glGetIntegerv(0x8069 /* GL_TEXTURE_BINDING_2D */, &texture)
	return texture != 0 && b.upload(native, uint32(texture))
}

func UseVideoUpload(upload func(uintptr, uint32) bool) func() {
	b := &videoUploadBinding{upload}
	videoUpload.Lock()
	videoUpload.current = b
	videoUpload.Unlock()
	videoUploadHook.Store(&uploadBoundElement)
	var once sync.Once
	return func() {
		once.Do(func() {
			videoUpload.Lock()
			defer videoUpload.Unlock()
			if videoUpload.current == b {
				videoUpload.current = nil
			}
		})
	}
}

func uploadElement(native uintptr) bool {
	if fn := videoUploadHook.Load(); fn != nil {
		return (*fn)(native)
	}
	return false
}
