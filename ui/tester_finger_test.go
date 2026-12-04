package ui

import (
	"slices"
	"testing"
)

func TestTesterPointerPositionAtClick(t *testing.T) {
	var overAtClick, overAtRelease []bool
	var pressed bool
	tt := NewTester(func(c *Context) {
		box := Box(c).Fill()
		_, _, over := box.PointerPosition()
		down := box.Pressed()
		if pressed && !down {
			overAtRelease = append(overAtRelease, over)
		}
		pressed = down
		if box.Clicked() {
			overAtClick = append(overAtClick, over)
		}
	}, 100, 100)
	tt.FingerDown(50, 50)
	tt.FingerUp(50, 50)
	tt.FingerDown(50, 50)
	tt.FingerCancel()
	tt.ClickAt(50, 50)
	if !slices.Equal(overAtRelease, []bool{false, false, true}) {
		t.Errorf("pointer over box at release: %v, want [false false true] (lift, cancel, mouse)", overAtRelease)
	}
	if !slices.Equal(overAtClick, []bool{false, true}) {
		t.Fatalf("pointer over box at click: %v, want [false true] (finger, then mouse)", overAtClick)
	}
}
