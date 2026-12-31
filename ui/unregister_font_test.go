package ui

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"golang.org/x/image/font/gofont/gomono"
)

// TestUnregisterFontReShapesOnScreenText checks that calling ui.UnregisterFont
// removes the family from FontFamilies and causes on-screen text using that
// family to re-lay out with the fallback font on the next frame (#4224).
func TestUnregisterFontReShapesOnScreenText(t *testing.T) {
	const family = "MyGo UI Unregister Mono"
	t.Cleanup(func() { _ = UnregisterFont(family) })

	if err := RegisterFont(slices.Clone(gomono.TTF), family); err != nil {
		t.Fatal(err)
	}

	var narrow, wide Element
	tt := NewTester(func() {
		Column().Style(style.Align(style.Start)).Children(func() {
			narrow = Text("iiiiiiii").Style(style.Font(family), style.FontSize(20))
			wide = Text("mmmmmmmm").Style(style.Font(family), style.FontSize(20))
		})
	}, 400, 120)
	tt.Frame()

	if diff := math.Abs(float64(narrow.Bounds().W - wide.Bounds().W)); diff >= 0.5 {
		t.Fatalf("while registered, mono widths differed: i=%v m=%v", narrow.Bounds().W, wide.Bounds().W)
	}
	found := false
	for _, f := range FontFamilies() {
		if f.Registered && strings.EqualFold(f.Name, family) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("FontFamilies did not include %q while registered", family)
	}

	if err := UnregisterFont(family); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if narrow.Bounds().W >= wide.Bounds().W-1 {
		t.Errorf("after UnregisterFont, text did not fall back to proportional font: i=%v m=%v", narrow.Bounds().W, wide.Bounds().W)
	}
	for _, f := range FontFamilies() {
		if f.Registered && strings.EqualFold(f.Name, family) {
			t.Errorf("FontFamilies still includes unregistered family %q", family)
		}
	}
}
