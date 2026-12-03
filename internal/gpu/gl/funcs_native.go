//go:build darwin || linux || windows || (freebsd && cgo) || (netbsd && cgo)

package gl

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Native GL / GLES 3 function pointers shared by Linux (libepoxy), Android
// (libGLESv3), and external hosts (UseContext).
var (
	loadOnce     sync.Once
	errLoad      error
	loadedNative bool

	glGetString                           func(name uint32) uintptr
	glGetError                            func() uint32
	glGetIntegerv                         func(name uint32, data *int32)
	glBindSampler                         func(unit, sampler uint32)
	glCreateShader                        func(typ uint32) uint32
	glShaderSource                        func(shader uint32, count int32, sources **byte, lengths *int32)
	glCompileShader                       func(shader uint32)
	glGetShaderiv                         func(shader, name uint32, out *int32)
	glGetShaderInfoLog                    func(shader uint32, size int32, length *int32, log *byte)
	glDeleteShader                        func(shader uint32)
	glCreateProgram                       func() uint32
	glAttachShader                        func(program, shader uint32)
	glLinkProgram                         func(program uint32)
	glGetProgramiv                        func(program, name uint32, out *int32)
	glGetProgramInfoLog                   func(program uint32, size int32, length *int32, log *byte)
	glUseProgram                          func(program uint32)
	glDeleteProgram                       func(program uint32)
	glGetUniformLocation                  func(program uint32, name string) int32
	glGetUniformBlockIndex                func(program uint32, name string) uint32
	glUniformBlockBinding                 func(program, index, binding uint32)
	glBindBufferBase                      func(target, index, buffer uint32)
	glUniform1i                           func(location, v int32)
	glUniform2f                           func(location int32, x, y float32)
	glUniform1f                           func(location int32, v float32)
	glUniform2i                           func(location, x, y int32)
	glUniform4i                           func(location, x, y, z, w int32)
	glCopyTexSubImage2D                   func(target uint32, level, xoff, yoff, x, y, w, h int32)
	glGenVertexArrays                     func(n int32, out *uint32)
	glBindVertexArray                     func(array uint32)
	glDeleteVertexArrays                  func(n int32, arrays *uint32)
	glGenBuffers                          func(n int32, out *uint32)
	glBindBuffer                          func(target, buffer uint32)
	glBufferData                          func(target uint32, size int, data unsafe.Pointer, usage uint32)
	glDeleteBuffers                       func(n int32, buffers *uint32)
	glEnableVertexAttrib                  func(index uint32)
	glVertexAttribPointer                 func(index uint32, size int32, typ uint32, normalized bool, stride int32, offset uintptr)
	glVertexAttribDivisor                 func(index, divisor uint32)
	glGenTextures                         func(n int32, out *uint32)
	glBindTexture                         func(target, texture uint32)
	glActiveTexture                       func(unit uint32)
	glTexImage2D                          func(target uint32, level, internalFormat, w, h, border int32, format, typ uint32, pix unsafe.Pointer)
	glTexSubImage2D                       func(target uint32, level, x, y, w, h int32, format, typ uint32, pix unsafe.Pointer)
	glTexParameteri                       func(target, name uint32, v int32)
	glDeleteTextures                      func(n int32, textures *uint32)
	glPixelStorei                         func(name uint32, v int32)
	glViewport                            func(x, y, w, h int32)
	glScissor                             func(x, y, w, h int32)
	glEnable                              func(cap uint32)
	glIsEnabled                           func(cap uint32) bool
	glDisable                             func(cap uint32)
	glBlendFunc                           func(src, dst uint32)
	glBlendFuncSeparate                   func(srcRGB, dstRGB, srcAlpha, dstAlpha uint32)
	glClearColor                          func(r, g, b, a float32)
	glClear                               func(mask uint32)
	glDrawArraysInstanced                 func(mode uint32, first, count, instances int32)
	glReadPixels                          func(x, y, w, h int32, format, typ uint32, pix unsafe.Pointer)
	glGenFramebuffers                     func(n int32, out *uint32)
	glBindFramebuffer                     func(target, fb uint32)
	glFramebufferTexture2D                func(target, attachment, texTarget, texture uint32, level int32)
	glCheckFramebufferState               func(target uint32) uint32
	glGetFramebufferAttachmentParameteriv func(target, attachment, pname uint32, params *int32)
	glDeleteFramebuffers                  func(n int32, fbs *uint32)
	glBlitFramebuffer                     func(sx0, sy0, sx1, sy1, dx0, dy0, dx1, dy1 int32, mask, filter uint32)
)

type hostContext struct {
	load           func() error
	currentContext func() uintptr
	contextVersion func() (int32, bool)
	hasExtension   func(string) bool
	hasContext     func() bool
}

var (
	contextMu sync.Mutex
	hostCtx   atomic.Pointer[hostContext]
)

// UseContext selects an external host's EGL/GLES function resolver and current-
// context identity before the GL loader runs. All host renderers in the process
// share the first installed resolver. Calling UseContext after the built-in
// platform GL loader has already initialized returns an error.
func UseContext(resolve func(string) uintptr, identity func() uintptr) error {
	if resolve == nil || identity == nil {
		return fmt.Errorf("gl: missing GLES context dispatch")
	}
	contextMu.Lock()
	defer contextMu.Unlock()
	if loadedNative {
		return fmt.Errorf("gl: GL loader already initialized")
	}
	if hostCtx.Load() == nil {
		hostCtx.Store(&hostContext{
			load:           func() error { return loadHost(resolve) },
			currentContext: identity,
			contextVersion: hostContextVersion,
			hasExtension:   hostHasExtension,
			hasContext:     hostHasContext,
		})
	}
	return nil
}

func loadHost(resolve func(string) uintptr) error {
	var missing []string
	gl := func(f any, name string) {
		p := resolve(name)
		if p == 0 {
			missing = append(missing, name)
			return
		}
		purego.RegisterFunc(f, p)
	}
	gl(&glGetString, "glGetString")
	gl(&glGetError, "glGetError")
	gl(&glGetIntegerv, "glGetIntegerv")
	gl(&glBindSampler, "glBindSampler")
	gl(&glCreateShader, "glCreateShader")
	gl(&glShaderSource, "glShaderSource")
	gl(&glCompileShader, "glCompileShader")
	gl(&glGetShaderiv, "glGetShaderiv")
	gl(&glGetShaderInfoLog, "glGetShaderInfoLog")
	gl(&glDeleteShader, "glDeleteShader")
	gl(&glCreateProgram, "glCreateProgram")
	gl(&glAttachShader, "glAttachShader")
	gl(&glLinkProgram, "glLinkProgram")
	gl(&glGetProgramiv, "glGetProgramiv")
	gl(&glGetProgramInfoLog, "glGetProgramInfoLog")
	gl(&glUseProgram, "glUseProgram")
	gl(&glDeleteProgram, "glDeleteProgram")
	gl(&glGetUniformLocation, "glGetUniformLocation")
	gl(&glGetUniformBlockIndex, "glGetUniformBlockIndex")
	gl(&glUniformBlockBinding, "glUniformBlockBinding")
	gl(&glBindBufferBase, "glBindBufferBase")
	gl(&glUniform1i, "glUniform1i")
	gl(&glUniform2f, "glUniform2f")
	gl(&glUniform1f, "glUniform1f")
	gl(&glUniform2i, "glUniform2i")
	gl(&glUniform4i, "glUniform4i")
	gl(&glCopyTexSubImage2D, "glCopyTexSubImage2D")
	gl(&glGenVertexArrays, "glGenVertexArrays")
	gl(&glBindVertexArray, "glBindVertexArray")
	gl(&glDeleteVertexArrays, "glDeleteVertexArrays")
	gl(&glGenBuffers, "glGenBuffers")
	gl(&glBindBuffer, "glBindBuffer")
	gl(&glBufferData, "glBufferData")
	gl(&glDeleteBuffers, "glDeleteBuffers")
	gl(&glEnableVertexAttrib, "glEnableVertexAttribArray")
	gl(&glVertexAttribPointer, "glVertexAttribPointer")
	gl(&glVertexAttribDivisor, "glVertexAttribDivisor")
	gl(&glGenTextures, "glGenTextures")
	gl(&glBindTexture, "glBindTexture")
	gl(&glActiveTexture, "glActiveTexture")
	gl(&glTexImage2D, "glTexImage2D")
	gl(&glTexSubImage2D, "glTexSubImage2D")
	gl(&glTexParameteri, "glTexParameteri")
	gl(&glDeleteTextures, "glDeleteTextures")
	gl(&glPixelStorei, "glPixelStorei")
	gl(&glViewport, "glViewport")
	gl(&glScissor, "glScissor")
	gl(&glEnable, "glEnable")
	gl(&glIsEnabled, "glIsEnabled")
	gl(&glDisable, "glDisable")
	gl(&glBlendFunc, "glBlendFunc")
	gl(&glBlendFuncSeparate, "glBlendFuncSeparate")
	gl(&glClearColor, "glClearColor")
	gl(&glClear, "glClear")
	gl(&glDrawArraysInstanced, "glDrawArraysInstanced")
	gl(&glReadPixels, "glReadPixels")
	gl(&glGenFramebuffers, "glGenFramebuffers")
	gl(&glBindFramebuffer, "glBindFramebuffer")
	gl(&glFramebufferTexture2D, "glFramebufferTexture2D")
	gl(&glCheckFramebufferState, "glCheckFramebufferStatus")
	gl(&glGetFramebufferAttachmentParameteriv, "glGetFramebufferAttachmentParameteriv")
	gl(&glDeleteFramebuffers, "glDeleteFramebuffers")
	gl(&glBlitFramebuffer, "glBlitFramebuffer")
	if len(missing) > 0 {
		return fmt.Errorf("gl: GLES context lacks %s", strings.Join(missing, ", "))
	}
	return nil
}

func hostContextVersion() (int32, bool) {
	var major, minor int32
	glGetIntegerv(0x821B, &major)
	glGetIntegerv(0x821C, &minor)
	return major*10 + minor, true
}

func hostHasExtension(name string) bool {
	// The host loader binds core GLES 3.0 only. Indexed fragment outputs of
	// EXT_blend_func_extended need a separate extension dispatch contract.
	if name == "GL_EXT_blend_func_extended" {
		return false
	}
	for _, ext := range strings.Fields(goString(glGetString(0x1F03))) {
		if ext == name {
			return true
		}
	}
	return false
}

func hostHasContext() bool { return glGetString(glVersion) != 0 }

func goString(p uintptr) string {
	if p == 0 {
		return ""
	}
	var b []byte
	for i := uintptr(0); ; i++ {
		c := *(*byte)(unsafe.Add(*(*unsafe.Pointer)(unsafe.Pointer(&p)), i))
		if c == 0 {
			return string(b)
		}
		b = append(b, c)
	}
}

// versionString describes the current context's version, for errors.
func versionString() string { return goString(glGetString(glVersion)) }

// rendererString names the current context's renderer.
func rendererString() string { return goString(glGetString(glRenderer)) }

// setShaderSource sets the source of a shader.
func setShaderSource(s uint32, src string) {
	b := append([]byte(src), 0)
	p := &b[0]
	glShaderSource(s, 1, &p, nil)
}

// shaderLog and programLog return what compiling a shader or linking a
// program logged.
func shaderLog(s uint32) string  { return infoLog(s, glGetShaderiv, glGetShaderInfoLog) }
func programLog(p uint32) string { return infoLog(p, glGetProgramiv, glGetProgramInfoLog) }

func infoLog(obj uint32, get func(uint32, uint32, *int32), read func(uint32, int32, *int32, *byte)) string {
	var n int32
	get(obj, glInfoLogLength, &n)
	if n <= 1 {
		return "no log"
	}
	buf := make([]byte, n)
	read(obj, n, nil, &buf[0])
	return strings.TrimSpace(string(buf[:n-1]))
}
