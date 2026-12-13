//go:build darwin && !ios

package e2e

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/internal/darwin"
)

func TestTrafficLightPositionAfterNativeLayout(t *testing.T) {
	for _, tc := range []struct {
		name  string
		panel bool
	}{{"window", false}, {"panel", true}} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWindow(t, mygo.WindowOptions{
				Width: 400, Height: 240, Hidden: true, Panel: tc.panel,
				TitleBarStyle: mygo.TitleBarHidden, TrafficLightPosition: &mygo.Point{X: 18, Y: 19},
			})
			positions := func() (points [3][2]float64) {
				for i := range points {
					points[i][0], points[i][1] = darwin.TestWindowButtonPosition(w.NativeHandle(), uintptr(i))
				}
				return points
			}
			var before, after [3][2]float64
			mygo.RunOnMain(func() {
				before = positions()
				darwin.TestRelayoutTitlebar(w.NativeHandle())
				after = positions()
			})
			if before[0] != [2]float64{18, 19} || after != before {
				t.Errorf("native title bar layout moved window buttons: before %v, after %v; want close at (18, 19) and all three buttons to stay in place", before, after)
			}
		})
	}
}
