package ui_test

import (
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTimeInputPartStyles(t *testing.T) {
	alarm := ui.NewSignal(time.Date(2026, 10, 4, 7, 30, 0, 0, time.UTC))
	idle := color.RGBA{R: 220, G: 238, B: 209, A: 255}
	focused := color.RGBA{R: 123, G: 43, B: 155, A: 255}
	separator := color.RGBA{R: 250, G: 143, B: 51, A: 255}
	tt := ui.NewTester(func() {
		ui.TimeInputWith(alarm, ui.TimeInputOptions{
			SegmentStyle: s.Of(
				s.Padding(3, 8),
				s.Background(s.RGB(idle.R, idle.G, idle.B)),
				s.Focused(s.Background(s.RGB(focused.R, focused.G, focused.B))),
			),
			SeparatorStyle: s.Of(s.Width(26), s.Background(s.RGB(separator.R, separator.G, separator.B))),
		}).Label("Alarm")
	}, 360, 120)
	t.Cleanup(tt.Close)

	step := func(name string) ui.AccessInfo {
		t.Helper()
		part, ok := tt.AccessByRole(ui.RoleStepper, name)
		if !ok {
			t.Fatalf("missing stepper %q", name)
		}
		return part
	}
	painted := func(r ui.Rect, want color.RGBA) {
		t.Helper()
		img := tt.Image()
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			for x := int(r.X); x < int(r.X+r.W); x++ {
				if img.RGBAAt(x, y) == want {
					return
				}
			}
		}
		t.Fatalf("no %v painted inside %+v", want, r)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}

	tt.SetLocale("en-GB")
	tt.SetRegion(i18n.Region{Locale: "en-GB", HourCycle: 24})
	hours, minutes := step("Alarm hours"), step("Alarm minutes")
	painted(hours.Bounds, idle)
	painted(minutes.Bounds, idle)
	colon, ok := tt.Find(":")
	if !ok || colon.W != 26 {
		t.Fatalf("separator at %+v, want a width of 26", colon)
	}
	painted(colon, separator)
	click("07")
	painted(hours.Bounds, focused)
	tt.Key(0, ui.KeyRight)
	painted(hours.Bounds, idle)
	painted(minutes.Bounds, focused)
	tt.Key(0, ui.KeyUp)
	if alarm.Peek().Minute() != 31 {
		t.Fatalf("stepping styled minutes gave %v", alarm.Peek())
	}

	tt.SetRegion(i18n.Region{Locale: "en-US", HourCycle: 12})
	tt.SetLocale("zh-Hans")
	day := step("")
	am, ok := tt.Find("上午")
	if !ok || am.X < day.Bounds.X || am.X+am.W > day.Bounds.X+day.Bounds.W {
		t.Fatalf("day period text at %+v, want it inside the first stepper at %+v", am, day.Bounds)
	}
	click("上午")
	painted(day.Bounds, focused)
	tt.Key(0, ui.KeyUp)
	if alarm.Peek().Hour() != 19 || alarm.Peek().Minute() != 31 {
		t.Fatalf("stepping the styled day period gave %v", alarm.Peek())
	}
}
