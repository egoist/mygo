//go:build windows && (amd64 || arm64)

package mygo

import (
	"os"
	"slices"
	"testing"
)

func TestToastRelaunchArguments(t *testing.T) {
	onMain(func() {
		saved, args := startedByToast, App.relaunchArgs
		App.relaunchArgs = nil
		startedByToast = true
		defer func() { startedByToast, App.relaunchArgs = saved, args }()
		if got := relaunchArguments(); len(got) != 0 {
			t.Errorf("replayed activation: %q", got)
		}
		App.relaunchArgs = []string{"--explicit"}
		if got := relaunchArguments(); !slices.Equal(got, App.relaunchArgs) {
			t.Errorf("explicit args lost: %q", got)
		}
		App.relaunchArgs = nil
		startedByToast = false
		if got := relaunchArguments(); !slices.Equal(got, os.Args[1:]) {
			t.Errorf("ordinary args lost: %q", got)
		}
	})
}
