package terminal

import (
	"bytes"
	"testing"
	"testing/synctest"
	"time"
)

// The timer runs on synctest's clock. No frames (or real time) pass
// while the terminal is in the background.
func TestCompressScrollback(t *testing.T) {
	loadLib(t)
	synctest.Test(t, func(t *testing.T) {
		x, err := New(Options{Conn: newPipe(), NoBlink: true})
		if err != nil {
			t.Fatal(err)
		}
		defer x.Close()
		tt := newTester(func() { show(x) }, 720, 360)
		x.Feed([]byte(lines(0, 8000, "\x1b[32m中文\x1b[0m line ")))
		x.ScrollToRow(500)
		tt.Frame()
		// Ask the library whether this history takes more than one
		// step on this platform. Reading it back unpacks it again.
		x.mu.Lock()
		more := x.term.Compress()
		x.mu.Unlock()
		x.Text()
		tt.Close()
		c := x.compression
		if c == nil || c.timer == nil {
			t.Fatal("no idle wait on unmount")
		}
		advance := func(d time.Duration) {
			time.Sleep(d)
			synctest.Wait()
		}
		advance(compressionIdle / 2)
		activity := c.activity
		x.Feed([]byte("one more\r\n"))
		before := x.Viewport()
		advance(compressionIdle / 2)
		if c.activity == activity || c.timer == nil {
			t.Fatal("output did not renew the idle wait")
		}
		want := x.Text()
		history := x.History()
		// One timer sees the reads. The next starts the pass.
		advance(2 * compressionIdle)
		if more && c.timer == nil {
			t.Fatal("no continuation after the first step")
		}
		// A read during a pass restarts the idle wait too.
		if c.timer != nil {
			x.Text()
			advance(compressionStep)
			if c.read || c.timer == nil {
				t.Fatal("the next step missed a read")
			}
		}
		advance(2 * compressionIdle)
		if c.timer != nil {
			t.Fatal("still scheduling after an idle pass")
		}
		if after := x.Viewport(); after != before {
			t.Fatalf("compression moved the viewport from %+v to %+v", before, after)
		}
		if x.Text() != want {
			t.Fatal("compression changed text")
		}
		if c.timer == nil {
			t.Fatal("reading back the text did not schedule compression again")
		}
		advance(2 * compressionIdle)
		if !bytes.Equal(x.History(), history) {
			t.Fatal("compression changed the VT history")
		}
		if c.timer == nil {
			t.Fatal("exporting history did not schedule compression again")
		}
		advance(2 * compressionIdle)
		if c.timer != nil {
			t.Fatal("history export did not settle")
		}
		x.Feed([]byte("new output\r\n"))
		if c.timer == nil {
			t.Fatal("output after a completed pass did not schedule another")
		}
		next := newTester(func() { show(x) }, 720, 360)
		defer next.Close()
		if x.compression != nil {
			t.Fatal("compressing with a view")
		}
	})
}

// A late callback must not touch a remounted terminal, a new timer on
// the same terminal, or the freed emulator.
func TestCompressionLifetime(t *testing.T) {
	loadLib(t)
	synctest.Test(t, func(t *testing.T) {
		x, err := New(Options{Conn: newPipe()})
		if err != nil {
			t.Fatal(err)
		}
		defer x.Close()
		x.Feed([]byte(lines(0, 4000, "history ")))
		if x.compression != nil {
			t.Fatal("scheduled on a terminal never shown")
		}
		mount := func() *tester { return newTester(func() { show(x) }, 640, 360) }
		old := mount()
		next := mount()
		old.Close()
		if x.compression != nil {
			t.Fatal("the old window started compression after a move")
		}
		x.Feed([]byte("\x1b[?1049hfull screen"))
		next.Close()
		c := x.compression
		if c == nil || c.timer == nil {
			t.Fatal("missed scrollback behind the alternate screen")
		}
		next = mount()
		x.compress(c)
		if c.timer.Stop() {
			t.Fatal("old timer still armed after remount")
		}
		next.Close()
		last := x.compression
		if last == nil || last == c {
			t.Fatal("reused the old compression")
		}
		x.compress(c)
		if c.timer.Stop() {
			t.Fatal("old timer restarted after another unmount")
		}
		x.Close()
		x.compress(last)
		if last.timer.Stop() || x.compression != nil {
			t.Fatal("still compressing after Close")
		}
	})
}
