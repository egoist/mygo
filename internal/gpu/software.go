package gpu

import "strings"

// SoftwareRenderer reports whether an OpenGL renderer of this name
// (GL_RENDERER) draws on the CPU, as Mesa's llvmpipe.
func SoftwareRenderer(name string) bool {
	name = strings.ToLower(name)
	for _, s := range []string{"llvmpipe", "softpipe", "swrast", "software rasterizer"} {
		if strings.Contains(name, s) {
			return true
		}
	}
	return false
}
