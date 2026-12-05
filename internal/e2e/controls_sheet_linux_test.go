//go:build linux && !android && (amd64 || arm64)

package e2e

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/internal/linux"
	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/ui"
)

// The controls' sheet follows the theme GTK loads as it changes while the
// app runs: the desktop switching its theme, as KDE does from its settings,
// reloads the sheet of the window's buttons, which carries Breeze's repair
// only under Breeze (#2794).
func TestControlsSheetFollowsTheme(t *testing.T) {
	// The setting counts only without GTK_THEME naming a theme over it.
	t.Setenv("GTK_THEME", "")
	w := newWindow(t, mygo.WindowOptions{Width: 400, Height: 200, TitleBarStyle: mygo.TitleBarHidden,
		Content: ui.View(func(c *ui.Context) { ui.Text(c, "controls sheet") })})
	repaired := func() bool {
		var b bool
		mygo.RunOnMain(func() { b = linux.TestControlsSheetLoaded(w.NativeHandle()) })
		return b
	}
	var before string
	mygo.RunOnMain(func() { before = linux.TestSetGTKTheme("Adwaita") })
	// The reset returns the setting to the desktop's own, which its changes
	// carry; it keeps the theme of the tests after this one unchanged.
	t.Cleanup(func() {
		mygo.RunOnMain(func() { linux.TestSetGTKTheme(before); linux.TestResetGTKTheme() })
	})
	// Under a theme of another name the sheet carries none of the repair.
	if !wait.Poll(func() bool { return !repaired() }) {
		t.Fatal("under Adwaita, the controls' sheet carries Breeze's repair")
	}
	mygo.RunOnMain(func() { linux.TestSetGTKTheme("Breeze") })
	if !wait.Poll(repaired) {
		t.Fatal("under Breeze, the controls' sheet did not load Breeze's repair")
	}
	// Back at the desktop's own theme: the repair goes as the theme does.
	mygo.RunOnMain(func() { linux.TestSetGTKTheme(before) })
	if strings.HasPrefix(strings.ToLower(before), "breeze") {
		if !wait.Poll(repaired) {
			t.Fatal("under Breeze again, the controls' sheet lost its repair")
		}
	} else if !wait.Poll(func() bool { return !repaired() }) {
		t.Fatalf("back at %q, the controls' sheet still carries Breeze's repair", before)
	}
}
