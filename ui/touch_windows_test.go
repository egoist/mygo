//go:build windows

package ui

import "testing"

func TestWindowsTouchEngineRegistered(t *testing.T) {
	if newTouch == nil {
		t.Fatal("expected newTouch to be registered on Windows")
	}
}
