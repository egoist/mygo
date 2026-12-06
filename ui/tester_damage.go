package ui

import (
	"fmt"
	"os"

	"github.com/egoist/mygo/internal/raster"
	"github.com/egoist/mygo/internal/scene"
)

// checkDamage, with MYGO_CHECK_DAMAGE=1, has every Tester draw each frame
// it presents only where it differs from the last (raster.Renderer, by the
// scene's Kept runs and scene.Differ), as renderers do, and compare it
// with the frame drawn whole: a frame whose pixels differ panics, naming
// where. It runs the tests of package ui as tests of what frames damage.
var checkDamage = os.Getenv("MYGO_CHECK_DAMAGE") == "1"

// damageCheck draws the frames a Tester presents in part and whole.
type damageCheck struct {
	part   raster.Renderer
	whole  raster.Image
	frames int
}

func (c *damageCheck) present(s *scene.Scene) {
	c.frames++
	c.part.Render(s)
	c.whole.Resize(s.Width, s.Height)
	raster.Render(&c.whole, s)
	got, want := c.part.Image, c.whole
	if got.W != want.W || got.H != want.H {
		panic(fmt.Sprintf("MYGO_CHECK_DAMAGE: frame %d drawn in part is %d×%d, whole %d×%d", c.frames, got.W, got.H, want.W, want.H))
	}
	for y := range want.H {
		a, b := got.Pix[y*got.Stride:][:4*want.W], want.Pix[y*want.Stride:][:4*want.W]
		for x := 0; x < len(a); x++ {
			if a[x] != b[x] {
				panic(fmt.Sprintf("MYGO_CHECK_DAMAGE: frame %d (%d ops, %d kept runs) drawn in part differs from it drawn whole at (%d, %d): %v, want %v",
					c.frames, len(s.Ops), len(s.Kept), x/4, y, a[x&^3:x&^3+4], b[x&^3:x&^3+4]))
			}
		}
	}
}
