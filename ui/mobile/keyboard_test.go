package mobile

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestKeyboardHeightFollowsInsetsAndZoom(t *testing.T) {
	type geometry struct{ bottom, keyboard float32 }
	var got []geometry
	tt := ui.NewTester(func() {
		c := ui.Current()
		safe, keyboard := c.SafeArea(), c.KeyboardHeight()
		ui.Effect(func() { got = append(got, geometry{safe.Get().Bottom, keyboard.Get()}) })
		ui.Text("Page")
	}, 400, 800)
	t.Cleanup(tt.Close)
	tt.SetInsets(0, 0, 160, 0)
	before := tt.Stats()
	tt.SetKeyboardHeight(80)
	tt.SetKeyboardHeight(100.5)
	if after := tt.Stats(); after.Measured != before.Measured || after.Arranged != before.Arranged {
		t.Fatal("keyboard movement inside the system inset triggered layout")
	}
	tt.SetKeyboardHeight(200)
	tt.SetInsets(0, 0, 34, 0)
	tt.SetZoom(2)
	tt.SetKeyboardHeight(0)

	want := []geometry{{0, 0}, {160, 0}, {160, 80}, {160, 100.5}, {200, 200}, {100, 100}, {17, 0}}
	if !slices.Equal(got, want) {
		t.Fatalf("geometry updates = %v, want %v", got, want)
	}
}

func TestBottomBarWithTallSystemInset(t *testing.T) {
	selected := ui.NewSignal(0)
	tt := ui.NewTester(func() {
		BottomBar(selected, BarButton{Label: "Home"}).Label("bar")
	}, 400, 800)
	t.Cleanup(tt.Close)
	tt.SetInsets(0, 0, 160, 0)
	if _, ok := tt.Find("bar"); !ok {
		t.Fatal("bottom bar disappeared when only the system inset grew")
	}
}
