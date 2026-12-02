package gl

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/ebitengine/purego"
)

// glExtensions is GL_EXTENSIONS, for glGetString.
const glExtensions = 0x1F03

func load() error {
	loadOnce.Do(func() {
		contextMu.Lock()
		h := hostCtx.Load()
		if h == nil {
			loadedNative = true
		}
		contextMu.Unlock()
		if h != nil {
			errLoad = h.load()
			return
		}
		lib, err := purego.Dlopen("libGLESv3.so", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			errLoad = fmt.Errorf("gl: cannot load libGLESv3: %w", err)
			return
		}
		var missing []string
		gl := func(f any, name string) {
			sym, err := purego.Dlsym(lib, name)
			if err != nil || sym == 0 {
				missing = append(missing, name)
				return
			}
			purego.RegisterFunc(f, sym)
		}
		opt := func(f any, name string) {
			sym, err := purego.Dlsym(lib, name)
			if err != nil || sym == 0 {
				return
			}
			purego.RegisterFunc(f, sym)
		}
		gl(&glGetString, "glGetString")
		gl(&glGetError, "glGetError")
		gl(&glGetIntegerv, "glGetIntegerv")
		opt(&glBindSampler, "glBindSampler")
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
		opt(&glIsEnabled, "glIsEnabled")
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
		opt(&glGetFramebufferAttachmentParameteriv, "glGetFramebufferAttachmentParameteriv")
		gl(&glDeleteFramebuffers, "glDeleteFramebuffers")
		gl(&glBlitFramebuffer, "glBlitFramebuffer")
		if len(missing) > 0 {
			errLoad = fmt.Errorf("gl: libGLESv3 lacks %s", strings.Join(missing, ", "))
			return
		}
		if runtime.GOARCH == "arm" {
			softFloatArgs(gl)
		}
		errLoad = loadEGL()
	})
	return errLoad
}

func currentContext() uintptr {
	if h := hostCtx.Load(); h != nil {
		return h.currentContext()
	}
	if eglGetCurrentContext == nil {
		return 0
	}
	return eglGetCurrentContext()
}

// contextVersion returns the version of the current context, major × 10 +
// minor: always OpenGL ES on Android, as "OpenGL ES 3.2 ...".
func contextVersion() (version int32, es bool) {
	if h := hostCtx.Load(); h != nil {
		return h.contextVersion()
	}
	v := strings.TrimPrefix(versionString(), "OpenGL ES ")
	var major, minor int32
	fmt.Sscanf(v, "%d.%d", &major, &minor)
	return major*10 + minor, true
}

// hasExtension reports whether the current context has an extension.
func hasExtension(name string) bool {
	if h := hostCtx.Load(); h != nil {
		return h.hasExtension(name)
	}
	for _, e := range strings.Fields(goString(glGetString(glExtensions))) {
		if e == name {
			return true
		}
	}
	return false
}

// hasContext reports whether a context is current.
func hasContext() bool {
	if h := hostCtx.Load(); h != nil {
		return h.hasContext()
	}
	return currentContext() != 0
}
