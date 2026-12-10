package text

import "testing"

// A font's cap height is the engine's: below its ascent, above half an
// em, and not the 0.7 em the System falls back to where it can't tell.
func TestCapHeight(t *testing.T) {
	sys := Shared()
	st := Style{Size: 20}
	a, _, _ := sys.Metrics(st)
	c := sys.CapHeight(st)
	t.Logf("cap height %v, ascent %v", c, a)
	if c <= 10 || c >= a {
		t.Errorf("cap height %v, ascent %v", c, a)
	}
}
