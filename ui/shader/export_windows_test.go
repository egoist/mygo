package shader

import "github.com/egoist/mygo/internal/gpu/d3d11"

// WaitPrecompiled waits for the goroutine compiling s's code for
// Direct3D, whose allocations testing.AllocsPerRun would count as the
// draws'.
func WaitPrecompiled(s *Shader) { d3d11.WaitEffect(s.fx.HLSL.Source) }
