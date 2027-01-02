package mobile

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/mobile/wire"
	"github.com/egoist/mygo/internal/platform"
)

// glueHost is the host's glue as start finds it, before the app made its
// backend: it answers calls on the caller's thread.
type glueHost struct {
	fonts        []string
	unregistered []string
}

func (h *glueHost) call([]byte) []byte { return nil }
func (h *glueHost) post()              {}
func (h *glueHost) callHere(msg []byte) []byte {
	r := wire.Reader{Buf: msg}
	switch r.Uvarint() {
	case wire.CallRegisterFont:
		r.Bytes()
		family := r.String()
		h.fonts = append(h.fonts, family)
		var w wire.Writer
		w.String(family)
		w.String("")
		return w.Buf
	case wire.CallUnregisterFont:
		family := r.String()
		h.unregistered = append(h.unregistered, family)
		var w wire.Writer
		w.String("")
		return w.Buf
	default:
		return nil
	}
}

// A font registered before App.Run, as an app's main does first, reaches
// the host: the backend comes only with App.Run.
func TestRegisterFontBeforeBackend(t *testing.T) {
	old := current.Swap(nil)
	t.Cleanup(func() { current.Store(old) })
	h := &glueHost{}
	theHost = h
	t.Cleanup(func() { theHost = nil })
	family, err := RegisterFont([]byte("font"), "Brand")
	if err != nil || family != "Brand" {
		t.Fatalf("RegisterFont = %q, %v", family, err)
	}
	if len(h.fonts) != 1 {
		t.Fatalf("the host got %q", h.fonts)
	}
	if err := UnregisterFont("Brand"); err != nil {
		t.Fatalf("UnregisterFont = %v", err)
	}
	if len(h.unregistered) != 1 || h.unregistered[0] != "Brand" {
		t.Fatalf("the host unregistered %q", h.unregistered)
	}
}

// A font registered before the glue started Go with its host, as an app's
// init functions do, waits for the host, and UnregisterFont before the host
// drops it from the pending list.
func TestRegisterFontBeforeHost(t *testing.T) {
	old := current.Swap(nil)
	t.Cleanup(func() { current.Store(old) })
	theHost = nil
	t.Cleanup(func() { theHost = nil; earlyFonts.fonts = nil })
	family, err := RegisterFont([]byte("font"), "Brand")
	if err != nil || family != "Brand" {
		t.Fatalf("RegisterFont = %q, %v", family, err)
	}
	if _, err := RegisterFont([]byte("font"), "DropMe"); err != nil {
		t.Fatalf("RegisterFont DropMe = %v", err)
	}
	if err := UnregisterFont("dropme"); err != nil {
		t.Fatalf("UnregisterFont = %v", err)
	}
	if _, err := RegisterFont([]byte("font"), ""); err == nil {
		t.Fatal("a font with no family registered before the host")
	}
	h := &glueHost{}
	theHost = h
	registerEarlyFonts(h)
	if len(h.fonts) != 1 || h.fonts[0] != "Brand" {
		t.Fatalf("the host got %q", h.fonts)
	}
}

// The keyboard moving the caret as a trackpad does tells the content how.
func TestTextFloat(t *testing.T) {
	b, h := startBackend(t)
	w, wh := surfaceWindow(t, b, h)
	var got []platform.SurfaceEvent
	h.onUI(func() {
		wh.hears = func(ev platform.SurfaceEvent) {
			if ev.Kind == platform.SurfaceFloatCaret {
				got = append(got, platform.SurfaceEvent{Text: ev.Text, X: ev.X, Y: ev.Y})
			}
		}
	})
	want := []platform.SurfaceEvent{{Text: "begin", X: 10, Y: 20}, {Text: "update", X: 12.5, Y: -3}, {Text: "end"}}
	for _, ev := range want {
		deliver(encodeEvent(func(wr *wire.Writer) {
			wr.Uvarint(wire.EventTextFloat)
			wr.Int(w.id)
			wr.String(ev.Text)
			wr.Float(ev.X)
			wr.Float(ev.Y)
		}), false)
	}
	settle(h)
	h.onUI(func() {
		if !slices.EqualFunc(got, want, func(a, b platform.SurfaceEvent) bool { return a.Text == b.Text && a.X == b.X && a.Y == b.Y }) {
			t.Errorf("the content heard %d events, %+v, want begin, update and end", len(got), got)
		}
	})
}
