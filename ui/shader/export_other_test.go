//go:build !darwin && !windows

package shader

// WaitPrecompiled returns at once: no goroutine compiles shaders' code
// here.
func WaitPrecompiled(s *Shader) {}
