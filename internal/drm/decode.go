//go:build linux && !android

package drm

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// Event types and codes of input-event-codes.h.
const (
	evSyn = 0
	evKey = 1
	evRel = 2
	evAbs = 3

	synReport  = 0
	synDropped = 3

	relX           = 0
	relY           = 1
	relHWheel      = 6
	relWheel       = 8
	relWheelHiRes  = 0x0b
	relHWheelHiRes = 0x0c

	absX            = 0
	absY            = 1
	absMTSlot       = 0x2f
	absMTPositionX  = 0x35
	absMTPositionY  = 0x36
	absMTTrackingID = 0x39

	propDirect        = 1
	propAccelerometer = 6

	// keyBytes holds a bit for every key code.
	keyBytes = 96

	// WheelStep is the DIPs a notch of a wheel scrolls, as GTK's.
	WheelStep = 50
	maxSlots  = 64
)

// inputEvent is the kernel's input_event, whose time fields are the size of a
// pointer (never syscall.Timeval, which differs on some 32-bit builds).
type inputEvent struct {
	Sec, Usec  uintptr
	Type, Code uint16
	Value      int32
}

// absInfo is the kernel's input_absinfo.
type absInfo struct {
	Value, Minimum, Maximum, Fuzz, Flat, Resolution int32
}

// bitset is a set of codes, as the kernel's bitmaps of a little-endian
// machine.
type bitset []byte

func (b bitset) has(i int) bool { return i/8 < len(b) && b[i/8]&(1<<(i%8)) != 0 }
func (b bitset) set(i int)      { b[i/8] |= 1 << (i % 8) }

type evCaps struct{ ev, key, rel, abs, prop bitset }

// deviceClass is what a device is used as; one can be several.
type deviceClass uint8

const (
	classKeyboard deviceClass = 1 << iota
	classMouse
	classTouch
	// classPointerAbs is a pointer that reports positions, as the tablet of
	// a virtual machine.
	classPointerAbs
)

// classify returns what a device is, 0 for those the backend leaves alone:
// accelerometers, touchpads, joysticks and switches.
func classify(c evCaps) deviceClass {
	if c.prop.has(propAccelerometer) {
		return 0
	}
	var class deviceClass
	if c.ev.has(evAbs) && (c.abs.has(absX) && c.abs.has(absY) || c.abs.has(absMTPositionX)) {
		switch {
		case c.key.has(btnToolFinger) && !c.prop.has(propDirect):
			return 0 // a touchpad, which libinput handles
		case c.key.has(btnTouch) || c.prop.has(propDirect) && c.abs.has(absMTPositionX):
			class = classTouch
		case c.key.has(btnLeft):
			class = classPointerAbs
		}
	}
	if c.ev.has(evRel) && c.rel.has(relX) && c.rel.has(relY) && c.key.has(btnLeft) {
		class |= classMouse
	}
	if c.ev.has(evKey) {
		for code := 1; code < 0x100; code++ {
			if c.key.has(code) {
				return class | classKeyboard
			}
		}
	}
	return class
}

// hasLetterKeys reports whether keys includes any letter key (Q-P, A-L, Z-M),
// distinguishing a typing keyboard from power/volume button devices so EVIOCGRAB
// off a virtual terminal never steals KEY_POWER from logind.
func hasLetterKeys(keys bitset) bool {
	for _, r := range [][2]int{{16, 25}, {30, 38}, {44, 50}} {
		for code := r[0]; code <= r[1]; code++ {
			if keys.has(code) {
				return true
			}
		}
	}
	return false
}

// parseCalibration reads the calibration matrix from a device's udev record.
func parseCalibration(udev string) ([6]float64, bool) {
	for line := range strings.Lines(udev) {
		v, ok := strings.CutPrefix(strings.TrimSpace(line), "E:LIBINPUT_CALIBRATION_MATRIX=")
		if !ok {
			continue
		}
		fields := strings.Fields(v)
		var m [6]float64
		if len(fields) != len(m) {
			return m, false
		}
		for i, f := range fields {
			n, err := strconv.ParseFloat(f, 64)
			if err != nil {
				return [6]float64{}, false
			}
			m[i] = n
		}
		return m, true
	}
	return [6]float64{}, false
}

// evQuery asks a device for its state now.
type evQuery interface {
	absState(code uint16) (absInfo, error)
	mtSlots(code uint16, n int) ([]int32, error)
	keyState() (bitset, error)
}

type decoderConfig struct {
	class deviceClass
	// x and y are the ranges of the positions, of the contacts for a
	// multitouch screen.
	x, y absInfo
	// slots is the number of contacts of a multitouch screen (protocol B),
	// 0 for one that reports a single touch.
	slots                   int
	hiResWheel, hiResHWheel bool
	// calibration maps a touchscreen's positions; zero leaves them.
	calibration [6]float64
}

type slot struct {
	// tracking is the kernel's contact in the slot, reported the one the
	// backend was told of, -1 for none.
	tracking, reported int32
	id                 int // of the contact reported
	x, y               int32
	atX, atY           float64 // the position reported
}

// decoder turns a device's events into RawEvents.
type decoder struct {
	decoderConfig
	q   evQuery
	ids *int // the last contact ID, shared among devices

	slots         []slot
	current       int
	single        bool
	held          []uint32 // keys and buttons down
	absolute      [2]int32
	absMoved      bool
	rel           [2]int32
	wheel, hwheel int32
	dropped       bool
}

func newDecoder(cfg decoderConfig, q evQuery, ids *int) *decoder {
	d := &decoder{
		decoderConfig: cfg,
		q:             q,
		ids:           ids,
		single:        cfg.slots == 0,
		absolute:      [2]int32{cfg.x.Value, cfg.y.Value},
	}
	if cfg.class&classTouch != 0 {
		d.slots = make([]slot, min(max(cfg.slots, 1), maxSlots))
		for i := range d.slots {
			d.slots[i].tracking, d.slots[i].reported = -1, -1
		}
	}
	return d
}

func (d *decoder) touchscreen() bool { return d.class&classTouch != 0 }

// prime reads where the contacts of a screen or an absolute pointer are: the
// kernel sends only positions that change.
func (d *decoder) prime() {
	if d.class&classPointerAbs != 0 {
		if x, err := d.q.absState(absX); err == nil {
			d.absolute[0] = x.Value
		}
		if y, err := d.q.absState(absY); err == nil {
			d.absolute[1] = y.Value
		}
	}
	if !d.touchscreen() {
		return
	}
	if d.single {
		x, errX := d.q.absState(absX)
		y, errY := d.q.absState(absY)
		if errX == nil && errY == nil {
			d.slots[0].x, d.slots[0].y = x.Value, y.Value
		}
		return
	}
	d.syncPositions()
	if s, err := d.q.absState(absMTSlot); err == nil {
		d.current = int(s.Value)
	}
}

func (d *decoder) syncPositions() {
	xs, errX := d.q.mtSlots(absMTPositionX, len(d.slots))
	ys, errY := d.q.mtSlots(absMTPositionY, len(d.slots))
	if errX != nil || errY != nil {
		return
	}
	for i := range d.slots {
		d.slots[i].x, d.slots[i].y = xs[i], ys[i]
	}
}

func normalize(v int32, a absInfo) float64 {
	if a.Maximum <= a.Minimum {
		return 0
	}
	return min(max(float64(v-a.Minimum)/float64(a.Maximum-a.Minimum), 0), 1)
}

// touchAt returns a touch's position on the panel.
func (d *decoder) touchAt(s *slot) (float64, float64) {
	x, y := normalize(s.x, d.x), normalize(s.y, d.y)
	if m := d.calibration; m != ([6]float64{}) {
		x, y = m[0]*x+m[1]*y+m[2], m[3]*x+m[4]*y+m[5]
		x, y = min(max(x, 0), 1), min(max(y, 0), 1)
	}
	return x, y
}

func (d *decoder) handle(e inputEvent, emit func(RawEvent)) {
	at := time.Duration(e.Sec)*time.Second + time.Duration(e.Usec)*time.Microsecond
	if d.dropped {
		// The kernel dropped events: those up to the next report are half
		// of a picture.
		if e.Type == evSyn && e.Code == synReport {
			d.dropped = false
			d.resync(at, emit)
		}
		return
	}
	switch e.Type {
	case evSyn:
		switch e.Code {
		case synDropped:
			d.dropped = true
			d.rel, d.wheel, d.hwheel, d.absMoved = [2]int32{}, 0, 0, false
		case synReport:
			d.report(at, emit)
		}
	case evKey:
		d.keyEvent(at, uint32(e.Code), e.Value, emit)
	case evAbs:
		d.absEvent(e.Code, e.Value)
	case evRel:
		switch e.Code {
		case relX:
			d.rel[0] += e.Value
		case relY:
			d.rel[1] += e.Value
		case relWheel:
			if !d.hiResWheel {
				d.wheel += e.Value * 120
			}
		case relHWheel:
			if !d.hiResHWheel {
				d.hwheel += e.Value * 120
			}
		case relWheelHiRes:
			if d.hiResWheel {
				d.wheel += e.Value
			}
		case relHWheelHiRes:
			if d.hiResHWheel {
				d.hwheel += e.Value
			}
		}
	}
}

func (d *decoder) keyEvent(at time.Duration, code uint32, value int32, emit func(RawEvent)) {
	if value == 2 {
		return // the backend repeats keys itself
	}
	if code == btnTouch {
		if d.touchscreen() && d.single {
			d.slots[0].tracking = -1
			if value != 0 {
				d.slots[0].tracking = 0
			}
		}
		return
	}
	button := code >= btnLeft && code <= btnBack
	switch {
	case button && d.class&(classMouse|classPointerAbs) == 0:
		return
	case !button && (d.class&classKeyboard == 0 || code >= 0x100 && code < 0x160):
		return
	}
	d.press(at, code, value != 0, emit)
}

// press reports a key or button and remembers that it is down.
func (d *decoder) press(at time.Duration, code uint32, pressed bool, emit func(RawEvent)) {
	i := slices.Index(d.held, code)
	switch {
	case pressed && i < 0:
		d.held = append(d.held, code)
	case !pressed && i >= 0:
		d.held = slices.Delete(d.held, i, i+1)
	}
	kind := RawKey
	if code >= btnLeft && code <= btnBack {
		kind = RawPointerButton
	}
	emit(RawEvent{Kind: kind, Time: at, Code: code, Pressed: pressed})
}

func (d *decoder) absEvent(code uint16, v int32) {
	switch {
	case d.touchscreen() && !d.single:
		if code == absMTSlot {
			d.current = int(v)
			return
		}
		if d.current < 0 || d.current >= len(d.slots) {
			return
		}
		switch s := &d.slots[d.current]; code {
		case absMTTrackingID:
			s.tracking = v
		case absMTPositionX:
			s.x = v
		case absMTPositionY:
			s.y = v
		}
	case d.touchscreen():
		switch code {
		case absX:
			d.slots[0].x = v
		case absY:
			d.slots[0].y = v
		}
	case d.class&classPointerAbs != 0 && (code == absX || code == absY):
		d.absolute[code], d.absMoved = v, true
	}
}

// report emits what changed up to a SYN_REPORT.
func (d *decoder) report(at time.Duration, emit func(RawEvent)) {
	for i := range d.slots {
		s := &d.slots[i]
		if s.reported < 0 && s.tracking < 0 {
			continue
		}
		if s.reported != s.tracking {
			if s.reported >= 0 {
				emit(RawEvent{Kind: RawTouchUp, Time: at, TouchID: s.id, X: s.atX, Y: s.atY})
			}
			s.reported = s.tracking
			if s.tracking >= 0 {
				s.atX, s.atY = d.touchAt(s)
				*d.ids++
				s.id = *d.ids
				emit(RawEvent{Kind: RawTouchDown, Time: at, TouchID: s.id, X: s.atX, Y: s.atY})
			}
			continue
		}
		x, y := d.touchAt(s)
		if x != s.atX || y != s.atY {
			s.atX, s.atY = x, y
			emit(RawEvent{Kind: RawTouchMove, Time: at, TouchID: s.id, X: s.atX, Y: s.atY})
		}
	}
	if d.absMoved {
		d.absMoved = false
		emit(RawEvent{Kind: RawPointerMotionAbs, Time: at, X: normalize(d.absolute[0], d.x), Y: normalize(d.absolute[1], d.y)})
	}
	if d.rel != ([2]int32{}) {
		emit(RawEvent{Kind: RawPointerMotion, Time: at, X: float64(d.rel[0]), Y: float64(d.rel[1])})
		d.rel = [2]int32{}
	}
	if d.wheel != 0 || d.hwheel != 0 {
		// A wheel turned away scrolls toward the top of the content.
		emit(RawEvent{
			Kind: RawPointerScroll, Time: at,
			X: float64(d.hwheel) / 120 * WheelStep, Y: float64(-d.wheel) / 120 * WheelStep,
			Precise: d.wheel%120 != 0 || d.hwheel%120 != 0,
		})
		d.wheel, d.hwheel = 0, 0
	}
}

// resync asks the device how it is after events were lost.
func (d *decoder) resync(at time.Duration, emit func(RawEvent)) {
	keys, err := d.q.keyState()
	if err == nil {
		// Releases missed are told; a press missed is not made up.
		for _, code := range slices.Clone(d.held) {
			if !keys.has(int(code)) {
				d.press(at, code, false, emit)
			}
		}
	}
	switch {
	case !d.touchscreen():
		if d.class&classPointerAbs != 0 {
			d.prime()
		}
		return
	case d.single:
		d.prime()
		if err == nil && !keys.has(btnTouch) {
			d.slots[0].tracking = -1
		}
	default:
		d.prime()
		if ids, err := d.q.mtSlots(absMTTrackingID, len(d.slots)); err == nil {
			for i := range d.slots {
				d.slots[i].tracking = ids[i]
			}
		}
	}
	d.report(at, emit)
}

// release tells that the device is gone: its contacts are canceled and its
// keys let go.
func (d *decoder) release(at time.Duration, emit func(RawEvent)) {
	for i := range d.slots {
		if s := &d.slots[i]; s.reported >= 0 {
			emit(RawEvent{Kind: RawTouchCancel, Time: at, TouchID: s.id, X: s.atX, Y: s.atY})
			s.tracking, s.reported = -1, -1
		}
	}
	for _, code := range slices.Clone(d.held) {
		d.press(at, code, false, emit)
	}
}
