// Package controls shows the system's own controls in native UI: AppKit's
// on macOS, UIKit's on iOS and Material's on Android, in place of those
// package ui draws, for an app that wants the system's look and feel for
// them, its glass included.
//
//	controls.Switch(app.wifi, "Wi-Fi")
//	controls.Slider(app.volume, 0, 1)
//	controls.Button("Save", app.save, controls.ButtonOptions{Look: controls.Prominent})
//
// Each is an element of the view, made in it as those of package ui, bound
// to the same signals, and gone with what made it. Elsewhere, on Windows,
// Linux and in browsers, each is package ui's.
//
// They show above what the window draws (ui.NativeViewAbove).
package controls

import (
	"errors"
	"log"
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/controls/internal/systemcontrols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// What makes the system's controls, for tests to replace.
var (
	newButton     = systemcontrols.NewButton
	newSwitch     = systemcontrols.NewSwitch
	newSlider     = systemcontrols.NewSlider
	newSegmented  = systemcontrols.NewSegmented
	newDatePicker = systemcontrols.NewDatePicker
)

var warnOnce sync.Once

// system makes a control of the system's, which goes with the component
// being made, or reports that there is none.
func system[T interface{ Close() error }](make func() (T, error)) (v T, ok bool) {
	v, err := make()
	if err != nil {
		if !errors.Is(err, errors.ErrUnsupported) {
			// As under go run, which builds no native module.
			warnOnce.Do(func() { log.Printf("controls: drawing package ui's: %v", err) })
		}
		return v, false
	}
	ui.OnCleanup(func() { v.Close() })
	return v, true
}

// bind keeps a control and its signal at one value: set shows a value, and
// the function returned takes what the user chose. A control tells of a
// drag as it goes, and is ahead of what the signal holds: it is not set back
// to what it told.
func bind[T comparable](signal *ui.Signal[T], set func(T)) (chosen func(T)) {
	known := signal.Peek()
	set(known)
	show := func(v T) {
		if v != known {
			known = v
			set(v)
		}
	}
	ui.Watch(signal.Get, func(v, _ T) { show(v) })
	return func(v T) {
		known = v
		signal.Set(v)
		// What else follows the signal may have set another.
		show(signal.Peek())
	}
}

// Look is how a button is drawn.
type Look int

const (
	// Standard is the system's button, as ui.Button.
	Standard Look = iota
	// Prominent is for the main action of a view, filled in the system's
	// accent, as ui.PrimaryButton.
	Prominent
	// Glass is a button of the system's glass, for one that floats over what
	// the window draws: Standard on Android and before macOS 26 and iOS 26.
	Glass
	// ProminentGlass is glass in the accent: Prominent before those.
	ProminentGlass
)

// ButtonOptions say how a button looks.
type ButtonOptions struct {
	Look Look
	// Large makes it the system's large size.
	Large bool
	// Symbol is the name of an SF Symbol to show before the label, on macOS
	// and iOS.
	Symbol string
	// IconOnly shows the symbol alone: the label is its name for assistive
	// technology, and its tooltip on macOS. Where the button is Android's
	// or package ui's, which have no such symbols, it shows the label.
	IconOnly bool
}

// Button returns a button showing label, which runs onClick.
func Button[V ui.StringValue](label V, onClick func(), options ...ButtonOptions) ui.Element {
	var o ButtonOptions
	if len(options) > 0 {
		o = options[0]
	}
	v, ok := system(newButton)
	if !ok {
		if o.Look == Prominent || o.Look == ProminentGlass {
			return ui.PrimaryButton(label).OnClick(onClick)
		}
		return ui.Button(label).OnClick(onClick)
	}
	v.SetLook(systemcontrols.Look(o.Look), o.Large)
	title := func(s string) { v.SetTitle(s, o.Symbol, o.IconOnly) }
	if get := reads(label); get != nil {
		ui.Watch(get, func(s, _ string) { title(s) })
	} else {
		title(any(label).(string))
	}
	v.OnPress(onClick)
	return ui.NativeViewAbove(v)
}

// reads returns what reads a label that changes, nil for a string.
func reads(label any) func() string {
	switch l := label.(type) {
	case func() string:
		return l
	case interface{ Get() string }:
		return l.Get
	}
	return nil
}

// Switch returns a switch, which turns on on and off, and its label, which
// does too; without one, the switch alone.
func Switch(on *ui.Signal[bool], label string) ui.Element {
	v, ok := system(newSwitch)
	if !ok {
		return ui.Switch(on, label)
	}
	v.SetLabel(label)
	v.OnChange(bind(on, v.SetOn))
	if label == "" {
		return ui.NativeViewAbove(v)
	}
	return ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.NativeViewAbove(v)
		// The switch tells its name itself.
		ui.Text(label).AccessHidden(true).OnClick(func() { on.Set(!on.Peek()) })
	})
}

// Slider returns a slider setting value between lo and hi, as wide as its
// parent unless its style says.
func Slider(value *ui.Signal[float64], lo, hi float64) ui.Element {
	v, ok := system(newSlider)
	if !ok {
		return ui.Slider(value, lo, hi)
	}
	v.SetRange(lo, hi)
	v.OnChange(bind(value, func(x float64) {
		if !math.IsNaN(x) {
			v.SetValue(x)
		}
	}))
	return ui.NativeViewAbove(v).Style(style.MinWidth(80))
}

// Segmented returns a segmented control showing labels, of which selected
// is the index of the one chosen.
func Segmented(selected *ui.Signal[int], labels ...string) ui.Element {
	v, ok := system(newSegmented)
	if !ok {
		return ui.Segmented(selected, labels...).Element
	}
	v.SetLabels(labels)
	v.OnChange(bind(selected, v.SetSelected))
	return ui.NativeViewAbove(v)
}

// DatePicker returns a field showing date's day, which a calendar over it
// changes, as ui.DateInput. A day chosen keeps the time of day and the
// location of date.
func DatePicker(date *ui.Signal[time.Time]) ui.Element {
	v, ok := system(newDatePicker)
	if !ok {
		return ui.DateInput(date)
	}
	// The control chooses among days alone, of no time zone.
	day := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC)
	}
	known := day(date.Peek())
	v.SetDate(known)
	show := func(d time.Time) {
		if !d.Equal(known) {
			known = d
			v.SetDate(d)
		}
	}
	ui.Watch(func() time.Time { return day(date.Get()) }, func(d, _ time.Time) { show(d) })
	v.OnChange(func(d time.Time) {
		known = day(d.UTC())
		t := date.Peek()
		date.Set(time.Date(known.Year(), known.Month(), known.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location()))
		show(day(date.Peek()))
	})
	return ui.NativeViewAbove(v)
}
