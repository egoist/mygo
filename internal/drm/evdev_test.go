//go:build linux && !android

package drm

import (
	"reflect"
	"syscall"
	"testing"
	"time"
)

// fakeQuery is the state the kernel tells of an input device.
type fakeQuery struct {
	abs   map[uint16]int32
	slots map[uint16][]int32
	down  []int
}

func (q *fakeQuery) absState(code uint16) (absInfo, error) { return absInfo{Value: q.abs[code]}, nil }

func (q *fakeQuery) mtSlots(code uint16, n int) ([]int32, error) {
	v, ok := q.slots[code]
	if !ok {
		return nil, syscall.EINVAL
	}
	return v[:n], nil
}

func (q *fakeQuery) keyState() (bitset, error) {
	b := make(bitset, keyBytes)
	for _, k := range q.down {
		b.set(k)
	}
	return b, nil
}

func bits(n ...int) bitset {
	b := make(bitset, keyBytes)
	for _, i := range n {
		b.set(i)
	}
	return b
}

// feed gives a decoder events of (type, code, value) and returns what it
// reported.
func feed(d *decoder, events ...[3]int32) []RawEvent {
	var out []RawEvent
	for _, e := range events {
		d.handle(inputEvent{Sec: 2, Type: uint16(e[0]), Code: uint16(e[1]), Value: e[2]}, func(r RawEvent) { out = append(out, r) })
	}
	return out
}

func syn() [3]int32             { return [3]int32{evSyn, synReport, 0} }
func abs(c, v int32) [3]int32   { return [3]int32{evAbs, c, v} }
func key(c, v int32) [3]int32   { return [3]int32{evKey, c, v} }
func relev(c, v int32) [3]int32 { return [3]int32{evRel, c, v} }

const at = 2 * time.Second

func touch(kind RawEventKind, id int, x, y float64) RawEvent {
	return RawEvent{Kind: kind, Time: at, TouchID: id, X: x, Y: y}
}

func expect(t *testing.T, got []RawEvent, want ...RawEvent) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events = %+v\nwant     %+v", got, want)
	}
}

const (
	propPointer = 0
	btnJoystick = 0x120
)

func TestEvdevClassify(t *testing.T) {
	for _, c := range []struct {
		name string
		caps evCaps
		want deviceClass
	}{
		{"keyboard", evCaps{ev: bits(evKey), key: bits(keyEsc, 30, 57)}, classKeyboard},
		{"gpio keys", evCaps{ev: bits(evKey), key: bits(keyVolumeUp, keyPower)}, classKeyboard},
		{"mouse", evCaps{ev: bits(evKey, evRel), key: bits(btnLeft), rel: bits(relX, relY)}, classMouse},
		{"touchscreen", evCaps{ev: bits(evKey, evAbs), key: bits(btnTouch), abs: bits(absX, absY, absMTSlot, absMTPositionX, absMTPositionY), prop: bits(propDirect)}, classTouch},
		{"single touch", evCaps{ev: bits(evKey, evAbs), key: bits(btnTouch), abs: bits(absX, absY)}, classTouch},
		{"tablet", evCaps{ev: bits(evKey, evAbs), key: bits(btnLeft), abs: bits(absX, absY)}, classPointerAbs},
		{"touchpad", evCaps{ev: bits(evKey, evAbs), key: bits(btnTouch, btnToolFinger, btnLeft), abs: bits(absX, absY, absMTSlot, absMTPositionX, absMTPositionY), prop: bits(propPointer)}, 0},
		{"accelerometer", evCaps{ev: bits(evAbs), abs: bits(absX, absY), prop: bits(propAccelerometer)}, 0},
		{"joystick", evCaps{ev: bits(evKey, evAbs), key: bits(btnJoystick), abs: bits(absX, absY)}, 0},
		{"lid switch", evCaps{ev: bits(5)}, 0},
	} {
		if got := classify(c.caps); got != c.want {
			t.Errorf("%s: class %d, want %d", c.name, got, c.want)
		}
	}
	// M9: only keyboards with letter keys are grabbed off a VT; power/volume
	// buttons are read without EVIOCGRAB so logind still sees KEY_POWER.
	if !hasLetterKeys(bits(keyEsc, 30, 57)) {
		t.Error("keyboard with KEY_A not recognized as full keyboard")
	}
	if hasLetterKeys(bits(keyVolumeUp, keyPower)) {
		t.Error("power/volume button device falsely recognized as full keyboard")
	}
}

func newTouchDecoder(q *fakeQuery, slots int, cal [6]float64) *decoder {
	axis := absInfo{Minimum: 0, Maximum: 100}
	var ids int
	return newDecoder(decoderConfig{class: classTouch, x: axis, y: axis, slots: slots, calibration: cal}, q, &ids)
}

func TestEvdevProtocolAndSynDropped(t *testing.T) {
	q := &fakeQuery{}
	d := newTouchDecoder(q, 3, [6]float64{})

	// Two contacts, moved and lifted. The kernel sends only what changed.
	expect(t, feed(d, abs(absMTSlot, 0), abs(absMTTrackingID, 5), abs(absMTPositionX, 10), abs(absMTPositionY, 20), syn()),
		touch(RawTouchDown, 1, 0.1, 0.2))
	expect(t, feed(d, abs(absMTSlot, 1), abs(absMTTrackingID, 6), abs(absMTPositionX, 50), abs(absMTPositionY, 60), syn()),
		touch(RawTouchDown, 2, 0.5, 0.6))
	expect(t, feed(d, abs(absMTSlot, 0), abs(absMTPositionX, 30), syn()), touch(RawTouchMove, 1, 0.3, 0.2))
	expect(t, feed(d, syn()))
	// A contact replaced within one frame is lifted and put down.
	expect(t, feed(d, abs(absMTTrackingID, 7), abs(absMTPositionY, 40), syn()),
		touch(RawTouchUp, 1, 0.3, 0.2), touch(RawTouchDown, 3, 0.3, 0.4))
	expect(t, feed(d, abs(absMTTrackingID, -1), abs(absMTSlot, 1), abs(absMTTrackingID, -1), syn()),
		touch(RawTouchUp, 3, 0.3, 0.4), touch(RawTouchUp, 2, 0.5, 0.6))
	// The single touch axes of a multitouch device say nothing more.
	expect(t, feed(d, key(btnTouch, 1), abs(absX, 90), syn()))

	// Events lost: what follows until the next report is dropped, and the
	// device is asked how it is now. Slot 0 was lifted and slot 2 touched.
	expect(t, feed(d, abs(absMTSlot, 0), abs(absMTTrackingID, 8), abs(absMTPositionX, 10), abs(absMTPositionY, 10), syn()),
		touch(RawTouchDown, 4, 0.1, 0.1))
	q.abs = map[uint16]int32{absMTSlot: 2}
	q.slots = map[uint16][]int32{
		absMTTrackingID: {-1, -1, 9},
		absMTPositionX:  {10, 0, 70},
		absMTPositionY:  {10, 0, 80},
	}
	expect(t, feed(d, [3]int32{evSyn, synDropped, 0}, abs(absMTPositionX, 99), key(btnTouch, 0), syn()),
		touch(RawTouchUp, 4, 0.1, 0.1), touch(RawTouchDown, 5, 0.7, 0.8))
	// The current slot is the kernel's.
	expect(t, feed(d, abs(absMTPositionX, 75), syn()), touch(RawTouchMove, 5, 0.75, 0.8))

	// A device that goes away cancels its contacts.
	var out []RawEvent
	d.release(at, func(r RawEvent) { out = append(out, r) })
	expect(t, out, touch(RawTouchCancel, 5, 0.75, 0.8))
}

func TestEvdevSingleTouchAndCalibration(t *testing.T) {
	d := newTouchDecoder(&fakeQuery{}, 0, [6]float64{})
	expect(t, feed(d, abs(absX, 25), abs(absY, 75), key(btnTouch, 1), syn()), touch(RawTouchDown, 1, 0.25, 0.75))
	expect(t, feed(d, abs(absX, 50), syn()), touch(RawTouchMove, 1, 0.5, 0.75))
	expect(t, feed(d, key(btnTouch, 0), syn()), touch(RawTouchUp, 1, 0.5, 0.75))
	expect(t, feed(d, abs(absX, 60), syn()))

	// x' = 1-x, y' = y, clamped.
	d = newTouchDecoder(&fakeQuery{}, 0, [6]float64{-1, 0, 1, 0, 2, 0})
	expect(t, feed(d, abs(absX, 25), abs(absY, 75), key(btnTouch, 1), syn()), touch(RawTouchDown, 1, 0.75, 1))

	cal, ok := parseCalibration("I:1\nE:LIBINPUT_CALIBRATION_MATRIX=0 -1 1 1 0 0\nG:seat\n")
	if !ok || cal != [6]float64{0, -1, 1, 1, 0, 0} {
		t.Errorf("calibration = %v %v", cal, ok)
	}
	if _, ok := parseCalibration("E:LIBINPUT_CALIBRATION_MATRIX=1 2\n"); ok {
		t.Error("a short matrix parses")
	}
}

func TestEvdevKeysAndPointers(t *testing.T) {
	q := &fakeQuery{}
	var ids int
	d := newDecoder(decoderConfig{class: classKeyboard}, q, &ids)
	press := func(code uint32, pressed bool) RawEvent {
		return RawEvent{Kind: RawKey, Time: at, Code: code, Pressed: pressed}
	}
	// The kernel's repeats (value 2) are ignored.
	expect(t, feed(d, key(30, 1), syn(), key(30, 2), syn()), press(30, true))
	// A release lost is found again; a press lost is not made up.
	q.down = []int{31}
	expect(t, feed(d, [3]int32{evSyn, synDropped, 0}, syn()), press(30, false))
	expect(t, feed(d, key(32, 1), syn()), press(32, true))
	var out []RawEvent
	d.release(at, func(r RawEvent) { out = append(out, r) })
	expect(t, out, press(32, false))

	m := newDecoder(decoderConfig{class: classMouse}, q, &ids)
	expect(t, feed(m, relev(relX, 3), relev(relY, -4), key(btnLeft, 1), syn()),
		RawEvent{Kind: RawPointerButton, Time: at, Code: btnLeft, Pressed: true},
		RawEvent{Kind: RawPointerMotion, Time: at, X: 3, Y: -4})
	// A wheel turned away scrolls up, 50 DIPs a notch.
	expect(t, feed(m, relev(relWheel, 1), syn()), RawEvent{Kind: RawPointerScroll, Time: at, Y: -50})
	expect(t, feed(m, relev(relHWheel, 1), syn()), RawEvent{Kind: RawPointerScroll, Time: at, X: 50})

	// A wheel with fine steps reports both: only those count.
	h := newDecoder(decoderConfig{class: classMouse, hiResWheel: true}, q, &ids)
	expect(t, feed(h, relev(relWheelHiRes, -30), syn()), RawEvent{Kind: RawPointerScroll, Time: at, Y: 12.5, Precise: true})
	expect(t, feed(h, relev(relWheel, -1), relev(relWheelHiRes, -120), syn()), RawEvent{Kind: RawPointerScroll, Time: at, Y: 50})

	axis := absInfo{Minimum: 0, Maximum: 200}
	a := newDecoder(decoderConfig{class: classPointerAbs, x: axis, y: axis}, q, &ids)
	expect(t, feed(a, abs(absX, 100), abs(absY, 50), syn()), RawEvent{Kind: RawPointerMotionAbs, Time: at, X: 0.5, Y: 0.25})
}
