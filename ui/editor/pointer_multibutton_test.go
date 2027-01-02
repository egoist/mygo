package editor

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestMultiButtonPressDoesNotStrandAutoscroll verifies that pressing and
// releasing a secondary or middle mouse button while drag-selecting past the
// bottom of an editor.View does not steal pointer capture and leave the
// 16 ms autoscroll timer running after the primary button is released.
func TestMultiButtonPressDoesNotStrandAutoscroll(t *testing.T) {
	var b strings.Builder
	for i := range 120 {
		fmt.Fprintf(&b, "line %03d some editable content here\n", i)
	}
	st := &State{Buffer: NewBuffer(b.String())}
	var btn ui.Element
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			View(st).Style(style.Width(style.Fill), style.Height(160))
			btn = ui.Button("Outside").Style(style.Height(40))
		})
	}, 400, 240)
	defer tt.Close()

	// Start left-button drag selection inside editor, move over the button
	// below to engage autoscroll, click middle button on the button, then
	// release left button.
	tt.PressButton(ui.Point{X: 80, Y: 40}, 0, 1)
	below := btn.Bounds().Center()
	tt.MoveTo(below)
	tt.Advance(64 * time.Millisecond)
	tt.PressButton(below, 2, 1)
	tt.ReleaseButton(below, 2)
	tt.ReleaseButton(below, 0)

	scrollAtRelease := st.ScrollY()
	tt.Advance(160 * time.Millisecond)
	if got := st.ScrollY(); got != scrollAtRelease {
		t.Fatalf("editor kept autoscrolling after primary release: ScrollY %v -> %v", scrollAtRelease, got)
	}
}
