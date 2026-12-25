//go:build windows

package text

// A probe, not to be merged: whether two text systems give a glyph the
// same bits on Windows, as the markdown view's font size test expects of
// two windows.

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/scene"
)

var zzThreadID = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentThreadId")

func zzTID() uint32 {
	r, _, _ := zzThreadID.Call()
	return uint32(r)
}

// zzShot is what a frame drew: its glyphs, with the bytes of each in its
// atlas, the first of them being the paragraph's from para on.
type zzShot struct {
	glyphs     []scene.Glyph
	bits       [][]byte
	para       int
	head, body *Layout
	tid        uint32
	rooms      int
}

// zzFrame paints a heading and a paragraph as ui paints a frame.
func zzFrame(s *System, size float32) zzShot {
	r := zzShot{tid: zzTID()}
	s.BeginFrame()
	s.TextParams()
	r.head = s.Layout(Params{Text: "A heading", Style: Style{Size: size * 2, Weight: 700}})
	r.body = s.Layout(Params{Text: "A paragraph with strong text, code and a note.", Style: Style{Size: size}})
	var gs []scene.Glyph
	for try := 0; ; try++ {
		gs = gs[:0]
		gs, _ = s.AppendGlyphs(gs, r.head, 0, 0, 1, 0, 0, -1e6, 1e6, 0, true, true, scene.Color{}, 0)
		r.para = len(gs)
		gs, _ = s.AppendGlyphs(gs, r.body, 0, 60, 1, 0, 0, -1e6, 1e6, 0, true, true, scene.Color{}, 0)
		if try == 2 || !s.Full() {
			break
		}
		s.MakeRoom()
		r.rooms++
	}
	s.EndFrame()
	r.glyphs = gs
	for _, g := range gs {
		a := s.MaskAtlas
		if g.Colored || g.Subpixel {
			a = s.ColorAtlas
		}
		w := int(g.UW) * a.BPP
		bits := make([]byte, 0, w*int(g.VH))
		for y := range int(g.VH) {
			o := ((int(g.V)+y)*a.W + int(g.U)) * a.BPP
			bits = append(bits, a.Pix[o:o+w]...)
		}
		r.bits = append(r.bits, bits)
	}
	return r
}

// zzEngineGlyph rasterizes the paragraph's first glyph with the system's
// engine alone, as a frame does on an opaque background.
func zzEngineGlyph(s *System, l *Layout) bitmap {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := l.Lines[0].Glyphs[0]
	q, n, _ := s.place(g.Font, 1, s.subpixel, g.X)
	return s.engine().glyph(g.Font, g.ID, 1, float32(q)/float32(n), g.Font.shadeFor(0), s.subpixel)
}

// zzDiff tells how two glyphs' bytes differ.
func zzDiff(a, b []byte) string {
	if len(a) != len(b) {
		return fmt.Sprintf("%d and %d bytes", len(a), len(b))
	}
	n, most := 0, 0
	var where []string
	for i := range a {
		if a[i] == b[i] {
			continue
		}
		n++
		d := int(a[i]) - int(b[i])
		if d < 0 {
			d = -d
		}
		most = max(most, d)
		if len(where) < 10 {
			where = append(where, fmt.Sprintf("%d:%d/%d", i, a[i], b[i]))
		}
	}
	return fmt.Sprintf("%d of %d bytes differ, by at most %d: %s", n, len(a), most, strings.Join(where, " "))
}

// zzOnNewThread runs f on a thread that runs nothing else, and ends with it.
func zzOnNewThread(f func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		f()
	}()
	<-done
}

func TestZZGlyphBits(t *testing.T) {
	seconds, _ := strconv.Atoi(os.Getenv("ZZ_SECONDS"))
	if seconds == 0 {
		t.Skip("a probe")
	}
	sizes := []float32{20, 16, 13, 26}
	end := time.Now().Add(time.Duration(seconds) * time.Second)
	var idle []*System
	take := func(reuse bool) (*System, string) {
		if n := len(idle); reuse && n > 0 {
			s := idle[n-1]
			idle = idle[:n-1]
			s.Reuse()
			return s, "reused"
		}
		return New(), "new"
	}
	type count struct {
		rounds, differ, otherThread, differOtherThread int
		glyphs                                         map[int]int
	}
	counts := map[string]*count{}
	var engineTwice, engineNotAtlasA, engineNotAtlasB, enginesDiffer, rounds, printed int
	logf := func(format string, args ...any) {
		if printed < 40 {
			printed++
			t.Logf(format, args...)
		}
	}
	for round := 0; time.Now().Before(end); round++ {
		size := sizes[round%len(sizes)]
		mode := round / len(sizes) % 8
		a, aKind := take(mode&1 != 0)
		a1 := zzFrame(a, size)
		a2 := zzFrame(a, size)
		b, bKind := take(mode&2 != 0)
		var b1 zzShot
		thread := "the same goroutine"
		if mode&4 != 0 {
			thread = "a new thread"
			zzOnNewThread(func() { b1 = zzFrame(b, size) })
		} else {
			b1 = zzFrame(b, size)
		}
		rounds++
		name := fmt.Sprintf("A %s, B %s on %s", aKind, bKind, thread)
		c := counts[name]
		if c == nil {
			c = &count{glyphs: map[int]int{}}
			counts[name] = c
		}
		c.rounds++
		other := a1.tid != b1.tid
		if other {
			c.otherThread++
		}
		differ := false
		if len(a2.glyphs) != len(b1.glyphs) || len(a1.glyphs) != len(a2.glyphs) {
			differ = true
			logf("round %d size %v %s: %d, %d and %d glyphs", round, size, name, len(a1.glyphs), len(a2.glyphs), len(b1.glyphs))
		} else {
			for i := range a2.glyphs {
				if !bytes.Equal(a1.bits[i], a2.bits[i]) {
					differ = true
					logf("round %d size %v %s: glyph %d differs between A's frames: %s", round, size, name, i, zzDiff(a1.bits[i], a2.bits[i]))
				}
				if bytes.Equal(a2.bits[i], b1.bits[i]) {
					continue
				}
				differ = true
				c.glyphs[i]++
				ga, gb := a2.glyphs[i], b1.glyphs[i]
				logf("round %d size %v %s: glyph %d (the paragraph's first is %d) differs: %s\n\tA %dx%d at %d,%d subpixel %v, thread %d, %d rooms; B %dx%d at %d,%d subpixel %v, thread %d, %d rooms",
					round, size, name, i, a2.para, zzDiff(a2.bits[i], b1.bits[i]),
					ga.UW, ga.VH, ga.U, ga.V, ga.Subpixel, a1.tid, a1.rooms, gb.UW, gb.VH, gb.U, gb.V, gb.Subpixel, b1.tid, b1.rooms)
			}
		}
		if differ {
			c.differ++
			if other {
				c.differOtherThread++
			}
		}
		// The engines alone, for the paragraph's first glyph.
		if a2.para < len(a2.glyphs) && b1.para < len(b1.glyphs) {
			ea, eb1, eb2 := zzEngineGlyph(a, a2.body), zzEngineGlyph(b, b1.body), zzEngineGlyph(b, b1.body)
			if !bytes.Equal(eb1.pix, eb2.pix) {
				engineTwice++
				logf("round %d size %v %s: B's engine gave other bits the second time: %s", round, size, name, zzDiff(eb1.pix, eb2.pix))
			}
			if !bytes.Equal(ea.pix, eb1.pix) {
				enginesDiffer++
				logf("round %d size %v %s: the engines differ: %s", round, size, name, zzDiff(ea.pix, eb1.pix))
			}
			if !bytes.Equal(ea.pix, a2.bits[a2.para]) {
				engineNotAtlasA++
				logf("round %d size %v %s: A's engine now differs from A's atlas (%dx%d, subpixel %v): %s", round, size, name, ea.w, ea.h, ea.subpixel, zzDiff(ea.pix, a2.bits[a2.para]))
			}
			if !bytes.Equal(eb1.pix, b1.bits[b1.para]) {
				engineNotAtlasB++
				logf("round %d size %v %s: B's engine now differs from B's atlas (%dx%d, subpixel %v): %s", round, size, name, eb1.w, eb1.h, eb1.subpixel, zzDiff(eb1.pix, b1.bits[b1.para]))
			}
		}
		if len(idle) < 4 {
			idle = append(idle, a, b)
		}
	}
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		c := counts[name]
		t.Logf("SUM glyphs %s: %d rounds, %d differ (glyphs %v); B on another thread in %d, of which %d differ", name, c.rounds, c.differ, c.glyphs, c.otherThread, c.differOtherThread)
	}
	t.Logf("SUM glyphs engines: %d rounds; the same engine twice differs %d, two engines differ %d, engine and atlas differ A %d B %d", rounds, engineTwice, enginesDiffer, engineNotAtlasA, engineNotAtlasB)
}

// TestZZScratch checks whether DirectWrite writes every byte of the
// buffer a ClearType glyph is read into, which the engine does not clear
// between glyphs.
func TestZZScratch(t *testing.T) {
	if os.Getenv("ZZ_SECONDS") == "" {
		t.Skip("a probe")
	}
	s := New()
	s.BeginFrame()
	s.TextParams()
	e, ok := s.engine().(*dwrite)
	if !ok {
		t.Fatal("no DirectWrite")
	}
	t.Logf("SUM scratch settings: ClearType %v, aliased %v, BGR %v, level %v, factory2 %v, factory3 %v, subpixel %v, %d CPUs",
		e.clearType, e.aliased, e.bgr, e.clearLevel, e.factory2 != 0, e.factory3 != 0, s.subpixel, runtime.NumCPU())
	glyphs, differ := 0, 0
	for _, size := range []float32{13, 16, 20, 26, 32} {
		for _, weight := range []int{400, 700} {
			l := s.Layout(Params{Text: "A paragraph with strong text, code and a note. 0123456789 WMQ@gjy", Style: Style{Size: size, Weight: weight}})
			mode, gridFit := e.mode(l.Lines[0].Glyphs[0].Font, 1)
			t.Logf("size %v weight %d: rendering mode %d, grid fit %d", size, weight, mode, gridFit)
			for _, g := range l.Lines[0].Glyphs {
				if g.Font == nil || g.Object {
					continue
				}
				for q := range 6 {
					dx := float32(q) / 6
					fill := func(v byte) bitmap {
						buf := e.scratch[:cap(e.scratch)]
						for i := range buf {
							buf[i] = v
						}
						return e.glyph(g.Font, g.ID, 1, dx, 0, true)
					}
					e.glyph(g.Font, g.ID, 1, dx, 0, true) // the buffer is large enough from here on
					zero, ones, again := fill(0), fill(0xff), fill(0)
					if zero.w <= 0 {
						continue
					}
					glyphs++
					if !bytes.Equal(zero.pix, ones.pix) || !bytes.Equal(zero.pix, again.pix) {
						differ++
						if differ <= 12 {
							t.Logf("size %v weight %d glyph %d at %d/6 (%dx%d, subpixel %v): after zeros and after 0xff: %s; after zeros twice: %s",
								size, weight, g.ID, q, zero.w, zero.h, zero.subpixel, zzDiff(zero.pix, ones.pix), zzDiff(zero.pix, again.pix))
						}
					}
				}
			}
		}
	}
	t.Logf("SUM scratch: %d glyphs, %d differ with what the buffer held before", glyphs, differ)
}
