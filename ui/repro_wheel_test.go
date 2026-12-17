package ui

import (
	"testing"
	"time"
)

func TestWheelReversalBeforeFirstFrameAtBottom(t *testing.T) {
	s := NewScrollState()
	tt := wheelView(s)
	tt.SetReduceMotion(false)
	p := Point{100, 100}
	tt.Scroll(p, 0, 800)
	if s.Y() != 800 {
		t.Fatalf("initial offset = %v", s.Y())
	}

	wheelNotch(tt, p, -99)
	for range 6 {
		wheelNotch(tt, p, 99)
	}
	tt.Advance(time.Second)
	if s.Y() != s.MaxY() {
		t.Fatalf("offset = %v, want %v", s.Y(), s.MaxY())
	}
}
