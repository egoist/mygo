//go:build windows && (amd64 || arm64)

package windows

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// The pointer structs are laid out as Windows's headers lay them out on
// 64-bit Windows.
func TestPointerInfoLayout(t *testing.T) {
	if n := unsafe.Sizeof(pointerInfo{}); n != 96 {
		t.Errorf("POINTER_INFO is %d bytes, want 96", n)
	}
	if n := unsafe.Sizeof(pointerPenInfo{}); n != 120 {
		t.Errorf("POINTER_PEN_INFO is %d bytes, want 120", n)
	}
	if n := unsafe.Sizeof(pointerTouchInfo{}); n != 144 {
		t.Errorf("POINTER_TOUCH_INFO is %d bytes, want 144", n)
	}
	if o := unsafe.Offsetof(pointerInfo{}.PerformanceCount); o != 80 {
		t.Errorf("PerformanceCount at %d, want 80", o)
	}
	if o := unsafe.Offsetof(pointerPenInfo{}.Pressure); o != 104 {
		t.Errorf("POINTER_PEN_INFO's pressure at %d, want 104", o)
	}
	if o := unsafe.Offsetof(pointerTouchInfo{}.Pressure); o != 140 {
		t.Errorf("POINTER_TOUCH_INFO's pressure at %d, want 140", o)
	}
	if o := unsafe.Offsetof(pointerTouchInfo{}.Contact); o != 104 {
		t.Errorf("POINTER_TOUCH_INFO's rcContact at %d, want 104", o)
	}
}

func TestPointerSampleTime(t *testing.T) {
	for _, c := range []struct {
		name      string
		count     uint64
		frequency uint64
		time      uint32
		want      float64
	}{
		{"fractional", 37_500, 10_000_000, 99, 3.75},
		{"older", 12_500, 10_000_000, 99, 1.25},
		{"no counter", 0, 10_000_000, 12345, 12345},
		{"no frequency", 37_500, 0, 12345, 12345},
		{"unavailable", 0, 0, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			info := pointerInfo{Time: c.time, PerformanceCount: c.count}
			if got := pointerTime(&info, c.frequency); got != c.want {
				t.Errorf("sample time %v ms, want %v ms", got, c.want)
			}
		})
	}
}

func TestPenSampleAxes(t *testing.T) {
	info := pointerPenInfo{Info: pointerInfo{Pixel: point{10, 20}, PerformanceCount: 25_000},
		Pressure: 768, TiltX: -90, TiltY: 90, Rotation: 359}
	for _, mask := range []uint32{0, penMaskPressure, penMaskTiltX, penMaskTiltY, penMaskRotation,
		penMaskPressure | penMaskTiltX | penMaskTiltY | penMaskRotation} {
		info.Mask = mask
		got := penSample(&info, 10_000_000)
		want := pointerSample{kind: platform.PointerPen, at: point{10, 20}, time: 2.5}
		if mask&penMaskPressure != 0 {
			want.pressure = 0.75
		}
		if mask&penMaskTiltX != 0 {
			want.tiltX = -90
		}
		if mask&penMaskTiltY != 0 {
			want.tiltY = 90
		}
		if mask&penMaskRotation != 0 {
			want.twist = 359
		}
		if got != want {
			t.Errorf("mask %#x: %+v, want %+v", mask, got, want)
		}
	}
}

type penSampleHandler struct {
	platform.WindowHandler
	events []platform.SurfaceEvent
	move   func()
}

func (h *penSampleHandler) SurfaceEvent(ev platform.SurfaceEvent) bool {
	h.events = append(h.events, ev)
	if h.move != nil {
		h.move()
	}
	return false
}

func TestPenHistorySamples(t *testing.T) {
	const frequency = 10_000_000
	history := []pointerPenInfo{
		{Info: pointerInfo{Pixel: point{30, 60}, PerformanceCount: 37_500}, Mask: 15, Pressure: 768, TiltX: -30, TiltY: 30, Rotation: 270},
		{Info: pointerInfo{Pixel: point{20, 40}, PerformanceCount: 25_000}, Mask: 15, Pressure: 512, TiltX: -20, TiltY: 20, Rotation: 180},
		{Info: pointerInfo{Pixel: point{10, 20}, PerformanceCount: 12_500}, Mask: 15, Pressure: 256, TiltX: -10, TiltY: 10, Rotation: 90},
	}
	for _, stationary := range []bool{false, true} {
		t.Run(map[bool]string{false: "moving", true: "stationary"}[stationary], func(t *testing.T) {
			h := &penSampleHandler{}
			s := &surface{w: &window{h: h}, buttons: 1}
			if stationary {
				s.sample.at = history[0].Info.Pixel
			}
			s.penUpdate(penSample(&history[0], frequency), history, frequency)
			if !stationary && len(h.events) != 2 {
				t.Fatalf("before promotion: got %d samples, want the two older points", len(h.events))
			}
			scale := 96 / float64(s.dpi())
			latest := s.sample.event(platform.PointerMove, 30*scale, 60*scale)
			s.sendPointer(latest)
			s.sendPointer(latest) // a repeated promotion must not duplicate the point
			if len(h.events) != 3 {
				t.Fatalf("got %d samples, want 3: %+v", len(h.events), h.events)
			}
			for i, got := range h.events {
				n := i + 1
				if got.Kind != platform.PointerMove || got.Pointer != platform.PointerPen ||
					got.X != float64(n*10)*scale || got.Y != float64(n*20)*scale || got.Time != float64(n)*1.25 ||
					got.Pressure != float64(n)*0.25 || got.TiltX != -n*10 || got.TiltY != n*10 || got.Twist != n*90 {
					t.Errorf("sample %d lost its position, time or pen axes: %+v", i, got)
				}
			}
		})
	}
}

func TestPenHistoryFallback(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(map[bool]string{false: "single sample", true: "history read failed"}[failed], func(t *testing.T) {
			h := &penSampleHandler{}
			s := &surface{w: &window{h: h}}
			var history []pointerPenInfo
			if failed {
				history = s.readPenHistory(0, 2) // no current native pointer owns this history
				if len(history) != 0 {
					t.Fatal("invalid pointer unexpectedly supplied history")
				}
			}
			p := pointerSample{kind: platform.PointerPen, at: point{10, 20}, time: 12.5,
				pressure: 0.75, tiltX: -15, tiltY: 30, twist: 270}
			s.penUpdate(p, history, 10_000_000)
			s.sendPointer(s.sample.event(platform.PointerMove, 10, 20))
			if len(h.events) != 1 {
				t.Fatalf("got %d samples after unavailable history, want the current sample", len(h.events))
			}
			got := h.events[0]
			if got.Time != 12.5 || got.Pressure != 0.75 || got.TiltX != -15 || got.TiltY != 30 || got.Twist != 270 {
				t.Errorf("fallback lost the current sample: %+v", got)
			}
		})
	}
}

func TestStationaryPenAxes(t *testing.T) {
	h := &penSampleHandler{}
	s := &surface{w: &window{h: h}, buttons: 1}
	p := pointerSample{kind: platform.PointerPen, at: point{10, 20}, time: 1, pressure: 0.5}
	s.sample = p
	for i := 1; i <= 3; i++ {
		p.time++
		switch i {
		case 1:
			p.pressure = 0.75
		case 2:
			p.tiltX, p.tiltY = -30, 45
		case 3:
			p.twist = 270
		}
		s.penUpdate(p, nil, 10_000_000)
		s.sendPointer(p.event(platform.PointerMove, 10, 20))
	}
	if len(h.events) != 3 {
		t.Fatalf("got %d stationary samples, want 3", len(h.events))
	}
	for i, got := range h.events {
		if got.Time != float64(i+2) || got.Pressure != 0.75 {
			t.Errorf("sample %d: %+v", i, got)
		}
	}
	if got := h.events[1]; got.TiltX != -30 || got.TiltY != 45 {
		t.Errorf("tilt-only update lost: %+v", got)
	}
	if got := h.events[2]; got.Twist != 270 {
		t.Errorf("twist-only update lost: %+v", got)
	}
}

func TestMousePointerSampleTime(t *testing.T) {
	s := &surface{sample: pointerSample{kind: platform.PointerPen, time: 3.75,
		pressure: 0.75, tiltX: -30, tiltY: 15, twist: 270}}
	if mouse := s.mouseSample(0, 12345); mouse != (pointerSample{kind: platform.PointerMouse, time: 12345}) {
		t.Errorf("physical mouse retained pen data instead of its message time: %+v", mouse)
	}
	if pen := s.mouseSample(miWpSignature, 99); pen != s.sample {
		t.Errorf("promoted pen lost its sample: %+v", pen)
	}
	if touch := s.mouseSample(miWpSignature|0x80, 100); touch != (pointerSample{kind: platform.PointerTouch, time: 100}) {
		t.Errorf("promoted finger retained the pen's sample: %+v", touch)
	}
}

func TestPromotedPenButtonsCarrySample(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	setExtra := user32.NewProc("SetMessageExtraInfo")
	previous, _, _ := setExtra.Call(miWpSignature)
	defer setExtra.Call(previous)
	h := &penSampleHandler{}
	s := &surface{w: &window{h: h}, sample: pointerSample{kind: platform.PointerPen,
		time: 3.75, pressure: 0.75, tiltX: -30, tiltY: 15, twist: 270}}
	lp := uintptr(20)<<16 | 10
	s.pointer(platform.PointerMove, lp, 0)
	s.pointer(platform.PointerDown, lp, 0)
	s.pointer(platform.PointerMove, lp, 0) // duplicate latest move
	s.pointer(platform.PointerUp, lp, 0)
	if len(h.events) != 3 {
		t.Fatalf("got %d events, want move, press, release: %+v", len(h.events), h.events)
	}
	for i, kind := range []platform.SurfaceEventKind{platform.PointerMove, platform.PointerDown, platform.PointerUp} {
		got := h.events[i]
		if got.Kind != kind || got.Pointer != platform.PointerPen || got.Time != 3.75 ||
			got.Pressure != 0.75 || got.TiltX != -30 || got.TiltY != 15 || got.Twist != 270 {
			t.Errorf("promoted event %d lost the native pen sample: %+v", i, got)
		}
	}
}

func TestPenHistoryNestedInput(t *testing.T) {
	h := &penSampleHandler{}
	s := &surface{w: &window{h: h}}
	history := []pointerPenInfo{
		{Info: pointerInfo{PerformanceCount: 30_000}},
		{Info: pointerInfo{PerformanceCount: 20_000}},
		{Info: pointerInfo{PerformanceCount: 10_000}},
	}
	h.move = func() {
		h.move = nil
		s.penUpdate(pointerSample{kind: platform.PointerPen, time: 5}, nil, 10_000_000)
	}
	s.penUpdate(penSample(&history[0], 10_000_000), history, 10_000_000)
	if len(h.events) != 2 || h.events[0].Time != 1 || h.events[1].Time != 5 {
		t.Errorf("older history resumed after nested input: %+v", h.events)
	}
}

func TestTouchPointerSampleTime(t *testing.T) {
	h := &penSampleHandler{}
	s := &surface{w: &window{h: h}, sample: pointerSample{kind: platform.PointerTouch, time: 12.75}}
	s.sendTouch([]platform.SurfaceEvent{{Kind: platform.PointerMove}, {Kind: platform.PointerUp}}, 0.5, 123, 12.75)
	if len(h.events) != 2 {
		t.Fatalf("got %d touch pointer events, want 2", len(h.events))
	}
	for _, got := range h.events {
		if got.Time != 12.75 || got.Pointer != platform.PointerTouch {
			t.Errorf("touch pointer lost its sample time: %+v", got)
		}
	}
}

// A finger's contact is the size of rcContact, where the touchscreen tells
// it (TOUCH_MASK_CONTACTAREA), as a palm erasing a whiteboard (#1879).
func TestTouchContact(t *testing.T) {
	info := pointerTouchInfo{Contact: rect{Left: 100, Top: 200, Right: 160, Bottom: 290}}
	if w, h := touchContact(&info); w != 0 || h != 0 {
		t.Errorf("no contact area in the mask: %d x %d, want 0 x 0", w, h)
	}
	info.Mask = touchMaskContactArea | touchMaskPressure
	if w, h := touchContact(&info); w != 60 || h != 90 {
		t.Errorf("contact %d x %d, want 60 x 90", w, h)
	}
}

// The cursors Windows lacks are drawn: opaque in the middle, transparent
// at the corners, at the cursor sizes of high DPIs too.
func TestDrawnCursors(t *testing.T) {
	for _, c := range []platform.Cursor{platform.CursorZoomIn, platform.CursorZoomOut, platform.CursorCell} {
		for _, size := range []int{32, 48, 64} {
			and, xor, hx, hy := cursorMasks(c, size)
			if len(and) != size*size/8 || len(xor) != len(and) {
				t.Fatalf("cursor %d at %d: masks of %d and %d bytes", c, size, len(and), len(xor))
			}
			bit := func(m []byte, x, y int) bool { return m[y*size/8+x/8]&(0x80>>(x%8)) != 0 }
			if !bit(and, 0, 0) || !bit(and, size-1, 0) || bit(xor, 0, 0) {
				t.Errorf("cursor %d at %d: a corner is not transparent", c, size)
			}
			if bit(and, hx, hy) {
				t.Errorf("cursor %d at %d: its hot spot %d, %d is transparent", c, size, hx, hy)
			}
		}
	}
	// The zoom glyphs leave room around them, as system cursors do (#2945).
	for _, c := range []platform.Cursor{platform.CursorZoomIn, platform.CursorZoomOut} {
		for _, size := range []int{32, 48, 64} {
			and, xor, _, _ := cursorMasks(c, size)
			ink := 0
			for y := range size {
				for x := range size {
					if and[y*size/8+x/8]&(0x80>>(x%8)) == 0 || xor[y*size/8+x/8]&(0x80>>(x%8)) != 0 {
						ink++
					}
				}
			}
			if frac := float64(ink) / float64(size*size); frac > 0.33 {
				t.Errorf("cursor %d at %d: ink covers %.2f of the cell", c, size, frac)
			}
		}
	}
	// The plus of zooming in crosses the lens, the minus of zooming out
	// does not.
	in, inXor, hx, hy := cursorMasks(platform.CursorZoomIn, 32)
	out, outXor, _, _ := cursorMasks(platform.CursorZoomOut, 32)
	above := (hy-3)*4 + hx/8
	mask := byte(0x80 >> (hx % 8))
	if in[above]&mask != 0 || inXor[above]&mask != 0 || out[above]&mask != 0 || outXor[above]&mask == 0 {
		t.Error("the plus and the minus are not told apart above the lens's center")
	}
}

// A touchpad scrolls precisely even when its driver sends whole notches;
// a mouse wheel's notches do not, while a fraction of one does.
func TestWheelPrecise(t *testing.T) {
	if n := unsafe.Sizeof(inputMessageSource{}); n != 8 {
		t.Errorf("INPUT_MESSAGE_SOURCE is %d bytes, want 8", n)
	}
	const imdtMouse = 0x02
	for _, c := range []struct {
		delta  int16
		device uint32
		want   bool
	}{
		{120, 0, false},
		{-240, imdtMouse, false},
		{40, 0, true},
		{-7, imdtMouse, true},
		{120, imdtTouchpad, true},
		{-360, imdtTouchpad, true},
	} {
		if got := wheelPrecise(c.delta, c.device); got != c.want {
			t.Errorf("wheelPrecise(%d, %#x) = %v, want %v", c.delta, c.device, got, c.want)
		}
	}
}
