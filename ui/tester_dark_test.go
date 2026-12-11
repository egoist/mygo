package ui

import (
	"testing"
)

// TestSystemAppearanceAfterOwnTheme: the desktop turns dark while the
// view shows its own light theme, and the view then goes back to
// System — SetTheme(nil) or SetThemes(light, dark). The Tester records
// the system's appearance even while the view has set its own theme,
// and System follows it, as a window follows the desktop's.
func TestSystemAppearanceAfterOwnTheme(t *testing.T) {
	for _, back := range []string{"SetThemes(light, dark)", "SetTheme(nil)"} {
		var ctx *Context
		light, dark := LightTheme(), DarkTheme()
		tt := NewTester(func() {
			ctx = Current()
			Button("Light").OnClick(func() { ctx.SetTheme(light) })
			Button("System").OnClick(func() {
				if back == "SetTheme(nil)" {
					ctx.SetTheme(nil)
				} else {
					ctx.SetThemes(light, dark)
				}
			})
		}, 200, 200)
		if err := tt.Click("Light"); err != nil {
			t.Fatal(err)
		}
		if ctx.Theme() != light {
			t.Fatalf("%s: the view's theme is not the light one", back)
		}
		tt.SetDark(true) // the desktop turns dark while the app shows its own light theme
		if ctx.Theme() != light {
			t.Fatalf("%s: SetDark changed the view's own theme", back)
		}
		if err := tt.Click("System"); err != nil {
			t.Fatal(err)
		}
		if !ctx.Theme().Dark {
			t.Errorf("%s: back to the system's appearance on a dark desktop: dark %v, want true", back, ctx.Theme().Dark)
		}
	}
}
