//go:build linux && !android && (amd64 || arm64 || loong64) && !mygo_drm

package gbm

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// OpenGL ES enumerations.
const (
	glTriangleStrip       = 0x0005
	glBlend               = 0x0BE2
	glScissorTest         = 0x0C11
	glColorBufferBit      = 0x4000
	glTexture2D           = 0x0DE1
	glTexture0            = 0x84C0
	glTextureMinFilter    = 0x2801
	glTextureMagFilter    = 0x2800
	glTextureWrapS        = 0x2802
	glTextureWrapT        = 0x2803
	glNearest             = 0x2600
	glClampToEdge         = 0x812F
	glRGBA                = 0x1908
	glRGBA8               = 0x8058
	glUnsignedByte        = 0x1401
	glRenderer            = 0x1F01
	glVertexShader        = 0x8B31
	glFragmentShader      = 0x8B30
	glCompileStatus       = 0x8B81
	glLinkStatus          = 0x8B82
	glFramebuffer         = 0x8D40
	glColorAttachment0    = 0x8CE0
	glFramebufferComplete = 0x8CD5
)

// library is the functions of libgbm, libEGL and libGLESv2 the presenter
// calls; tests fill it with fakes.
type library struct {
	createDevice   func(fd int32) uintptr
	destroyDevice  func(device uintptr)
	createSurface  func(device uintptr, w, h, format, flags uint32) uintptr
	destroySurface func(surface uintptr)
	lockFront      func(surface uintptr) uintptr
	releaseBuffer  func(surface, bo uintptr)
	boHandle       func(bo uintptr) uint64 // union gbm_bo_handle
	boStride       func(bo uintptr) uint32

	getPlatformDisplay  func(platform uint32, native uintptr, attribs *uintptr) uintptr
	initialize          func(display uintptr, major, minor *int32) uint32
	bindAPI             func(api uint32) uint32
	chooseConfig        func(display uintptr, attribs *int32, configs *uintptr, size int32, n *int32) uint32
	getConfigAttrib     func(display, config uintptr, attribute int32, value *int32) uint32
	createContext       func(display, config, share uintptr, attribs *int32) uintptr
	createWindowSurface func(display, config, window uintptr, attribs *int32) uintptr
	makeCurrent         func(display, draw, read, context uintptr) uint32
	swapBuffers         func(display, surface uintptr) uint32
	destroyEGLSurface   func(display, surface uintptr) uint32
	destroyContext      func(display, context uintptr) uint32
	terminate           func(display uintptr) uint32
	eglGetError         func() int32

	getString              func(name uint32) *byte
	createShader           func(kind uint32) uint32
	shaderSource           func(shader uint32, count int32, sources **byte, lengths *int32)
	compileShader          func(shader uint32)
	getShaderiv            func(shader, name uint32, out *int32)
	getShaderInfoLog       func(shader uint32, size int32, length *int32, log *byte)
	deleteShader           func(shader uint32)
	createProgram          func() uint32
	attachShader           func(program, shader uint32)
	linkProgram            func(program uint32)
	getProgramiv           func(program, name uint32, out *int32)
	useProgram             func(program uint32)
	deleteProgram          func(program uint32)
	getUniformLocation     func(program uint32, name string) int32
	uniform1i              func(location, v int32)
	uniform4fv             func(location, count int32, values *float32)
	genTextures            func(n int32, out *uint32)
	bindTexture            func(target, texture uint32)
	activeTexture          func(unit uint32)
	texImage2D             func(target uint32, level, internalFormat, w, h, border int32, format, kind uint32, pix unsafe.Pointer)
	texParameteri          func(target, name uint32, v int32)
	deleteTextures         func(n int32, textures *uint32)
	genFramebuffers        func(n int32, out *uint32)
	bindFramebuffer        func(target, framebuffer uint32)
	framebufferTexture2D   func(target, attachment, texTarget, texture uint32, level int32)
	checkFramebufferStatus func(target uint32) uint32
	deleteFramebuffers     func(n int32, framebuffers *uint32)
	invalidateFramebuffer  func(target uint32, count int32, attachments *uint32)
	bindVertexArray        func(array uint32)
	viewport               func(x, y, w, h int32)
	disable                func(capability uint32)
	clearColor             func(r, g, b, a float32)
	clear                  func(mask uint32)
	drawArrays             func(mode uint32, first, count int32)
}

// load loads the three libraries, once. A sync.Once inside a function
// avoids linking purego during package init when DRM is not used.
var (
	loadOnce  sync.Once
	loadedLib *library
	loadedErr error
)

func load() (*library, error) {
	loadOnce.Do(func() {
		loadedLib, loadedErr = loadLibs()
	})
	return loadedLib, loadedErr
}

func loadLibs() (*library, error) {
	var handles [3]uintptr
	for i, name := range []string{"libgbm.so.1", "libEGL.so.1", "libGLESv2.so.2"} {
		h, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return nil, fmt.Errorf("mygo: cannot load %s: %w", name, err)
		}
		handles[i] = h
	}
	libGBM, libEGL, libGLES := handles[0], handles[1], handles[2]
	var getProcAddress func(name string) uintptr
	sym, err := purego.Dlsym(libEGL, "eglGetProcAddress")
	if err != nil {
		return nil, fmt.Errorf("mygo: EGL has no eglGetProcAddress: %w", err)
	}
	purego.RegisterFunc(&getProcAddress, sym)

	l := &library{}
	var missing []error
	// find returns a function of lib, or of EGL's or OpenGL's those only
	// EGL knows.
	find := func(lib uintptr, name string) uintptr {
		if sym, err := purego.Dlsym(lib, name); err == nil && sym != 0 {
			return sym
		}
		if lib == libGBM {
			return 0
		}
		return getProcAddress(name)
	}
	bind := func(lib uintptr, fn any, name string) {
		if sym := find(lib, name); sym != 0 {
			purego.RegisterFunc(fn, sym)
		} else {
			missing = append(missing, fmt.Errorf("mygo: the GPU's libraries have no %s", name))
		}
	}
	bind(libGBM, &l.createDevice, "gbm_create_device")
	bind(libGBM, &l.destroyDevice, "gbm_device_destroy")
	bind(libGBM, &l.createSurface, "gbm_surface_create")
	bind(libGBM, &l.destroySurface, "gbm_surface_destroy")
	bind(libGBM, &l.lockFront, "gbm_surface_lock_front_buffer")
	bind(libGBM, &l.releaseBuffer, "gbm_surface_release_buffer")
	bind(libGBM, &l.boHandle, "gbm_bo_get_handle")
	bind(libGBM, &l.boStride, "gbm_bo_get_stride")

	if find(libEGL, "eglGetPlatformDisplay") != 0 {
		bind(libEGL, &l.getPlatformDisplay, "eglGetPlatformDisplay")
	} else {
		// Before EGL 1.5; no attributes are passed, whose type differs.
		bind(libEGL, &l.getPlatformDisplay, "eglGetPlatformDisplayEXT")
	}
	bind(libEGL, &l.initialize, "eglInitialize")
	bind(libEGL, &l.bindAPI, "eglBindAPI")
	bind(libEGL, &l.chooseConfig, "eglChooseConfig")
	bind(libEGL, &l.getConfigAttrib, "eglGetConfigAttrib")
	bind(libEGL, &l.createContext, "eglCreateContext")
	bind(libEGL, &l.createWindowSurface, "eglCreateWindowSurface")
	bind(libEGL, &l.makeCurrent, "eglMakeCurrent")
	bind(libEGL, &l.swapBuffers, "eglSwapBuffers")
	bind(libEGL, &l.destroyEGLSurface, "eglDestroySurface")
	bind(libEGL, &l.destroyContext, "eglDestroyContext")
	bind(libEGL, &l.terminate, "eglTerminate")
	bind(libEGL, &l.eglGetError, "eglGetError")

	bind(libGLES, &l.getString, "glGetString")
	bind(libGLES, &l.createShader, "glCreateShader")
	bind(libGLES, &l.shaderSource, "glShaderSource")
	bind(libGLES, &l.compileShader, "glCompileShader")
	bind(libGLES, &l.getShaderiv, "glGetShaderiv")
	bind(libGLES, &l.getShaderInfoLog, "glGetShaderInfoLog")
	bind(libGLES, &l.deleteShader, "glDeleteShader")
	bind(libGLES, &l.createProgram, "glCreateProgram")
	bind(libGLES, &l.attachShader, "glAttachShader")
	bind(libGLES, &l.linkProgram, "glLinkProgram")
	bind(libGLES, &l.getProgramiv, "glGetProgramiv")
	bind(libGLES, &l.useProgram, "glUseProgram")
	bind(libGLES, &l.deleteProgram, "glDeleteProgram")
	bind(libGLES, &l.getUniformLocation, "glGetUniformLocation")
	bind(libGLES, &l.uniform1i, "glUniform1i")
	bind(libGLES, &l.uniform4fv, "glUniform4fv")
	bind(libGLES, &l.genTextures, "glGenTextures")
	bind(libGLES, &l.bindTexture, "glBindTexture")
	bind(libGLES, &l.activeTexture, "glActiveTexture")
	bind(libGLES, &l.texImage2D, "glTexImage2D")
	bind(libGLES, &l.texParameteri, "glTexParameteri")
	bind(libGLES, &l.deleteTextures, "glDeleteTextures")
	bind(libGLES, &l.genFramebuffers, "glGenFramebuffers")
	bind(libGLES, &l.bindFramebuffer, "glBindFramebuffer")
	bind(libGLES, &l.framebufferTexture2D, "glFramebufferTexture2D")
	bind(libGLES, &l.checkFramebufferStatus, "glCheckFramebufferStatus")
	bind(libGLES, &l.deleteFramebuffers, "glDeleteFramebuffers")
	if sym := find(libGLES, "glInvalidateFramebuffer"); sym != 0 {
		purego.RegisterFunc(&l.invalidateFramebuffer, sym)
	}
	bind(libGLES, &l.bindVertexArray, "glBindVertexArray")
	bind(libGLES, &l.viewport, "glViewport")
	bind(libGLES, &l.disable, "glDisable")
	bind(libGLES, &l.clearColor, "glClearColor")
	bind(libGLES, &l.clear, "glClear")
	bind(libGLES, &l.drawArrays, "glDrawArrays")
	if len(missing) > 0 {
		return nil, errors.Join(missing...)
	}
	return l, nil
}
