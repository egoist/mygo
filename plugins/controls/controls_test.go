package controls

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/controls/internal/systemcontrols"
	"github.com/egoist/mygo/ui"
)

// fake is a control that keeps what it is set to. Its view is none, so that
// the window shows nothing of it.
type fake[T any] struct {
	set    []T
	change func(T)
	closed bool
	title  string
	press  func()
}

func (f *fake[T]) NativeView() uintptr                   { return 0 }
func (f *fake[T]) Close() error                          { f.closed = true; return nil }
func (f *fake[T]) OnChange(fn func(T))                   { f.change = fn }
func (f *fake[T]) SetLabel(string)                       {}
func (f *fake[T]) SetLabels([]string)                    {}
func (f *fake[T]) SetRange(lo, hi float64)               {}
func (f *fake[T]) SetOn(v T)                             { f.set = append(f.set, v) }
func (f *fake[T]) SetValue(v T)                          { f.set = append(f.set, v) }
func (f *fake[T]) SetSelected(v T)                       { f.set = append(f.set, v) }
func (f *fake[T]) SetDate(v T)                           { f.set = append(f.set, v) }
func (f *fake[T]) SetLook(systemcontrols.Look, bool)     {}
func (f *fake[T]) SetTitle(title, symbol string, b bool) { f.title = title + "/" + symbol }
func (f *fake[T]) OnPress(fn func())                     { f.press = fn }

func use[T any](t *testing.T, at *func() (T, error), v T, err error) {
	was := *at
	*at = func() (T, error) { return v, err }
	t.Cleanup(func() { *at = was })
}

func (f *fake[T]) took(t *testing.T, what string, want ...T) {
	t.Helper()
	if !slices.EqualFunc(f.set, want, func(a, b T) bool { return any(a) == any(b) }) {
		t.Errorf("%s: the control was set to %v, want %v", what, f.set, want)
	}
	f.set = nil
}

// A control shows its signal and sets it, and is not set back to what it
// told, as a slider dragged on since; what the app sets instead shows.
func TestBinding(t *testing.T) {
	f := &fake[float64]{}
	use[systemcontrols.Slider](t, &newSlider, f, nil)
	value, shown := ui.NewSignal(0.2), ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.Show(shown, func() { Slider(value, 0, 1) })
		ui.Watch(value.Get, func(v, _ float64) {
			if v > 0.9 {
				value.Set(0.9)
			}
		})
	}, 200, 100)
	f.took(t, "at first", 0.2)
	f.change(0.3)
	f.change(0.4)
	tt.Frame()
	f.took(t, "dragged")
	if value.Peek() != 0.4 {
		t.Errorf("dragged to 0.4, the signal is %v", value.Peek())
	}
	value.Set(0.3)
	tt.Frame()
	f.took(t, "set to an earlier value", 0.3)
	f.change(0.95)
	tt.Frame()
	f.took(t, "kept to what the app allows", 0.9)
	f.change(0.97)
	tt.Frame()
	f.took(t, "kept there again", 0.9)
	shown.Set(false)
	tt.Frame()
	if !f.closed {
		t.Error("the control outlives its element")
	}
}

// A day chosen keeps the time and the location of the signal's.
func TestDatePicker(t *testing.T) {
	f := &fake[time.Time]{}
	use[systemcontrols.DatePicker](t, &newDatePicker, f, nil)
	zone := time.FixedZone("far", 13*3600)
	date := ui.NewSignal(time.Date(2027, 1, 31, 23, 30, 0, 0, zone))
	tt := ui.NewTester(func() { DatePicker(date) }, 200, 100)
	noon := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.UTC) }
	f.took(t, "at first", noon(2027, 1, 31))
	f.change(noon(2027, 2, 1).In(time.FixedZone("here", -11*3600)))
	tt.Frame()
	f.took(t, "a day chosen")
	if want := time.Date(2027, 2, 1, 23, 30, 0, 0, zone); !date.Peek().Equal(want) || date.Peek().Location() != zone {
		t.Errorf("the date is %v, want %v", date.Peek(), want)
	}
	date.Set(date.Peek().Add(-time.Hour))
	tt.Frame()
	f.took(t, "another time that day")
	date.Set(date.Peek().AddDate(0, 0, 1))
	tt.Frame()
	f.took(t, "the next day", noon(2027, 2, 2))
}

func TestButton(t *testing.T) {
	f := &fake[int]{}
	use[systemcontrols.Button](t, &newButton, f, nil)
	n, clicks := ui.NewSignal("Save"), 0
	tt := ui.NewTester(func() {
		Button(n, func() { clicks++ }, ButtonOptions{Symbol: "star"})
	}, 200, 100)
	first := f.title
	n.Set("Saved")
	tt.Frame()
	f.press()
	if first != "Save/star" || f.title != "Saved/star" || clicks != 1 {
		t.Errorf("titled %q, then %q, and clicked %d times", first, f.title, clicks)
	}
}

// Where the system has none, the controls are package ui's.
func TestElsewhere(t *testing.T) {
	err := errors.ErrUnsupported
	use(t, &newButton, nil, err)
	use(t, &newSwitch, nil, err)
	use(t, &newSlider, nil, err)
	use(t, &newSegmented, nil, err)
	use(t, &newDatePicker, nil, err)
	on, view := ui.NewSignal(false), ui.NewSignal(0)
	clicks := 0
	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			Button("Save", func() { clicks++ }, ButtonOptions{Look: Prominent, Symbol: "star", IconOnly: true})
			Switch(on, "Wi-Fi")
			Slider(ui.NewSignal(0.5), 0, 1)
			Segmented(view, "List", "Grid")
			DatePicker(ui.NewSignal(time.Now()))
		})
	}, 400, 300)
	for _, label := range []string{"Save", "Wi-Fi", "Grid"} {
		if err := tt.Click(label); err != nil {
			t.Error(err)
		}
	}
	if clicks != 1 || !on.Peek() || view.Peek() != 1 {
		t.Errorf("clicked %d times, on %v, view %d", clicks, on.Peek(), view.Peek())
	}
}
