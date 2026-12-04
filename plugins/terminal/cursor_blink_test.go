package terminal

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCursorBlinkOnlyRepaints(t *testing.T) {
	loadLib(t)
	theme := &Theme{Foreground: ui.RGB(255, 255, 255), Background: ui.RGB(0, 0, 0), Cursor: ui.RGB(255, 0, 0)}
	term, err := New(Options{Conn: newPipe(), Theme: theme})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Feed([]byte("\x1b[1 q")) // a blinking block cursor

	builds, overlayPaints := 0, 0
	tt := ui.NewTesterWith(func(c *ui.Context) {
		builds++
		View(c, term).Fill().AutoFocus().DrawOver(func(*ui.Painter, ui.Rect) { overlayPaints++ })
	}, 240, 120, ui.TesterOptions{Now: time.Unix(100, 0)})
	tt.Frame() // build after the first paint has read the cursor state
	cursorOn := func() bool {
		x, y := cellCenter(term, 0, 0)
		c := tt.Image().RGBAAt(int(x), int(y))
		return c.R == 255 && c.G == 0 && c.B == 0
	}
	// The visible cursor alternates for a minute without rebuilding
	// the view or repainting its static overlay.
	const ticks = 100
	startBuilds, startPaints := builds, overlayPaints
	missed := 0
	for i := 1; i <= ticks; i++ {
		tt.Advance(blinkPeriod)
		if cursorOn() != (i%2 == 0) {
			missed++
		}
	}
	if built := builds - startBuilds; built != 0 {
		t.Errorf("cursor blinking rebuilt the view %d times in %d ticks", built, ticks)
	}
	if drawn := overlayPaints - startPaints; drawn != 0 {
		t.Errorf("cursor blinking repainted the overlay %d times in %d ticks", drawn, ticks)
	}
	if missed != 0 {
		t.Errorf("cursor visibility missed %d of %d blink phases", missed, ticks)
	}

	// Type halfway through the hidden phase. The cursor should stay
	// visible for a full interval after the input.
	tt.Advance(blinkPeriod + blinkPeriod/2)
	tt.Type("x")
	tt.Advance(blinkPeriod - time.Millisecond)
	if !cursorOn() {
		t.Error("typed text did not restart the visible blink phase")
	}
	tt.Advance(time.Millisecond)
	if cursorOn() {
		t.Error("cursor still visible after the restarted blink period")
	}
	tt.SetFocused(false)
	for range 2 {
		tt.Advance(blinkPeriod)
		if cursorOn() {
			t.Error("unfocused cursor became a filled block")
		}
	}
	tt.SetFocused(true)
	if !cursorOn() {
		t.Error("regaining focus did not restart the visible blink phase")
	}
}
