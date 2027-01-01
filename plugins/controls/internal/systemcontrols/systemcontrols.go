// Package systemcontrols is the native module of package controls: the
// system's controls, AppKit's on macOS, UIKit's on iOS and Material's on
// Android.
package systemcontrols

import (
	"time"

	"github.com/egoist/mygo/native"
)

// Look is how a button is drawn.
type Look int

const (
	Standard       Look = iota // the system's button
	Prominent                  // filled in the app's accent
	Glass                      // glass, before macOS 26 and iOS 26 the standard one
	ProminentGlass             // glass in the app's accent, before them the prominent one
)

// Button is NSButton or UIButton.
//
//mygo:native
type Button interface {
	native.View
	Close() error
	// SetLook sets how it is drawn, and whether it is a large one.
	SetLook(look Look, large bool)
	// SetTitle shows title after the SF Symbol named symbol, "" for none, or
	// only the symbol, title being its name.
	SetTitle(title, symbol string, iconOnly bool)
	// OnPress sets what runs as it is pressed.
	OnPress(f func())
}

// Switch is NSSwitch or UISwitch.
//
//mygo:native
type Switch interface {
	native.View
	Close() error
	// SetLabel names it for assistive technology.
	SetLabel(label string)
	SetOn(on bool)
	// OnChange sets what runs as the user changes it.
	OnChange(f func(on bool))
}

// Slider is NSSlider or UISlider.
//
//mygo:native
type Slider interface {
	native.View
	Close() error
	SetRange(lo, hi float64)
	SetValue(value float64)
	// OnChange sets what runs as the user drags it.
	OnChange(f func(value float64))
}

// Segmented is NSSegmentedControl or UISegmentedControl.
//
//mygo:native
type Segmented interface {
	native.View
	Close() error
	SetLabels(labels []string)
	// SetSelected chooses a segment, none for an index that has none.
	SetSelected(index int)
	// OnChange sets what runs as the user chooses one.
	OnChange(f func(index int))
}

// DatePicker is NSDatePicker or UIDatePicker, choosing a day. Its dates are
// noons in UTC.
//
//mygo:native
type DatePicker interface {
	native.View
	Close() error
	SetDate(date time.Time)
	// OnChange sets what runs as the user chooses a day.
	OnChange(f func(date time.Time))
}
