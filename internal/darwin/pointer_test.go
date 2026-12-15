//go:build darwin && !ios

package darwin

import "testing"

func TestTabletTiltDegrees(t *testing.T) {
	for _, c := range []struct {
		value float64
		want  int
	}{
		{-1, -90}, {-0.5, -45}, {0, 0}, {0.5, 45}, {1, 90}, {-2, -90}, {2, 90},
	} {
		if got := tabletTiltDegrees(c.value); got != c.want {
			t.Errorf("tabletTiltDegrees(%v) = %d, want %d", c.value, got, c.want)
		}
	}
}

func TestNormalizeTabletTwist(t *testing.T) {
	for _, c := range []struct {
		degrees float64
		want    int
	}{
		{-1, 359}, {0, 0}, {90, 90}, {359, 359}, {360, 0}, {721, 1}, {359.6, 0},
	} {
		if got := normalizeTwist(c.degrees); got != c.want {
			t.Errorf("normalizeTwist(%v) = %d, want %d", c.degrees, got, c.want)
		}
	}
}
