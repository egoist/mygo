package shader

import "github.com/egoist/mygo/internal/gpu/metal"

// WaitPrecompiled waits for the goroutine compiling s's code for Metal,
// whose allocations testing.AllocsPerRun would count as the draws'.
func WaitPrecompiled(s *Shader) { metal.WaitShader(s.fx.Metal.Source) }
