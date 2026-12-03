package ui

import (
	"math"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func TestDisabledColorsKeepInputAndAccessibilitySemantics(t *testing.T) {
	for _, explicitColors := range []bool{false, true} {
		clicks := 0
		var paragraph *node
		tt := coreNewTester(func(c *context) {
			theme := LightTheme()
			theme.DisableAutoDimming = explicitColors
			c.SetTheme(theme)
			coreColumn(c).Padding(10).Gap(4).Children(func() {
				if coreButtonBase(c).Label("Disabled").Size(30, 20).Background(RGB(0, 0, 0)).Disabled(true).Clicked() {
					clicks++
				}
				paragraph = coreRichText(c).Children(func() {
					coreText(c, "Inline").TextColor(RGB(0, 0, 0)).Disabled(true)
				})
				coreButton(c, "Enabled")
			})
		}, 140, 140)
		pixel := tt.Image().RGBAAt(15, 15)
		if explicitColors && pixel.R != 0 || !explicitColors && pixel.R == 0 {
			t.Fatalf("disabled block opacity: explicit=%v, pixel=%v", explicitColors, pixel)
		}
		if len(paragraph.spans) != 1 || (paragraph.spans[0].Color.A == 255) != explicitColors {
			t.Fatalf("disabled inline opacity: explicit=%v, spans=%+v", explicitColors, paragraph.spans)
		}
		tt.Click("Disabled")
		if clicks != 0 || tt.Focused("Disabled") {
			t.Fatal("disabled button accepted input")
		}
		tt.Key(0, KeyTab)
		if !tt.Focused("Enabled") {
			t.Fatal("Tab did not skip disabled button")
		}
		tt.send(platform.SurfaceEvent{Kind: platform.AccessibilityOn})
		n := accessNode(t, tt.h.access, platform.RoleButton, "Disabled")
		if n.States&platform.AccessDisabled == 0 {
			t.Fatal("disabled button lost accessibility state")
		}
		tt.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: n.ID, Action: platform.AccessPress})
		if clicks != 0 {
			t.Fatal("accessibility activated disabled button")
		}
	}
}

func TestDisableAutoDimmingThemed(t *testing.T) {
	for _, windowOptOut := range []bool{false, true} {
		var block, paragraph, outside *node
		tt := coreNewTester(func(c *context) {
			window, local := LightTheme(), LightTheme()
			window.DisableAutoDimming = windowOptOut
			local.DisableAutoDimming = !windowOptOut
			c.SetTheme(window)
			coreColumn(c).Children(func() {
				coreThemed(c, local).Children(func() {
					block = coreBox(c).Size(20, 20).Background(RGB(0, 0, 0)).Disabled(true)
					paragraph = coreRichText(c).Children(func() {
						coreText(c, "Inline").TextColor(RGB(0, 0, 0)).Disabled(true)
					})
				})
				outside = coreBox(c).Size(20, 20).Background(RGB(0, 0, 0)).Disabled(true)
			})
		}, 140, 140)
		img := tt.Image()
		for _, tc := range []struct {
			e        *node
			undimmed bool
		}{{block, !windowOptOut}, {outside, windowOptOut}} {
			pixel := img.RGBAAt(int(tc.e.x+5), int(tc.e.y+5))
			if (pixel.R == 0) != tc.undimmed {
				t.Errorf("window opt-out=%v: disabled block at y=%v has pixel %v, want undimmed=%v", windowOptOut, tc.e.y, pixel, tc.undimmed)
			}
		}
		if len(paragraph.spans) != 1 || (paragraph.spans[0].Color.A == 255) != !windowOptOut {
			t.Errorf("window opt-out=%v: scoped inline spans=%+v", windowOptOut, paragraph.spans)
		}
	}
}

// A theme's DisabledOpacity is the opacity disabled elements dim to, blocks
// and inline text alike, in a Themed scope its theme's, and the label of a
// field whose control is disabled dims to it too; 0, or a value outside
// (0, 1], dims to half.
func TestDisabledOpacity(t *testing.T) {
	for _, tc := range []struct{ opacity, want float32 }{
		{0, 0.5}, {0.64, 0.64}, {0.3, 0.3}, {1, 1}, {-1, 0.5}, {1.5, 0.5},
	} {
		var block, paragraph, scoped, field *node
		var name string
		tt := coreNewTester(func(c *context) {
			window, local := LightTheme(), LightTheme()
			window.DisabledOpacity = tc.opacity
			local.DisabledOpacity = 0.8
			c.SetTheme(window)
			coreColumn(c).AlignItems(Start).Children(func() {
				block = coreBox(c).Size(20, 20).Background(RGB(0, 0, 0)).Disabled(true)
				paragraph = coreRichText(c).Children(func() {
					coreText(c, "Inline").TextColor(RGB(0, 0, 0)).Disabled(true)
				})
				coreThemed(c, local).Children(func() {
					scoped = coreBox(c).Size(20, 20).Background(RGB(0, 0, 0)).Disabled(true)
				})
				field = coreField(c, "Name", func() { coreTextInput(c, &name).Disabled(true) })
			})
		}, 200, 200)
		img := tt.Image()
		// Black at opacity a over white is 255·(1−a).
		for _, b := range []struct {
			e    *node
			want float32
		}{{block, tc.want}, {scoped, 0.8}} {
			got := img.RGBAAt(int(b.e.x+5), int(b.e.y+5)).R
			if want := 255 * (1 - b.want); math.Abs(float64(got)-float64(want)) > 1 {
				t.Errorf("DisabledOpacity %v: a disabled block at y=%v is %v, want about %v", tc.opacity, b.e.y, got, want)
			}
		}
		if len(paragraph.spans) != 1 || math.Abs(float64(paragraph.spans[0].Color.A)-float64(255*tc.want)) > 1 {
			t.Errorf("DisabledOpacity %v: disabled inline spans=%+v, want alpha about %v", tc.opacity, paragraph.spans, 255*tc.want)
		}
		// The label's look is set as it paints (styleFn), and put back
		// after.
		label := textNode(field, "Name")
		if label == nil || label.styleFn == nil {
			t.Fatal("the field has no label, or the label no style")
		}
		label.styleFn(label)
		if !label.opacitySet || label.opacity != tc.want {
			t.Errorf("DisabledOpacity %v: the label of a disabled control has opacity %v (set %v), want %v", tc.opacity, label.opacity, label.opacitySet, tc.want)
		}
	}
}

// textNode returns the text element showing s in e, or nil.
func textNode(e *node, s string) *node {
	if e.kind == kindText && e.text == s {
		return e
	}
	for ch := e.first; ch != nil; ch = ch.next {
		if n := textNode(ch, s); n != nil {
			return n
		}
	}
	return nil
}
