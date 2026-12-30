//go:build linux && !android && (amd64 || arm64 || loong64)

package linux

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

// TestWebViewAt checks where the surface passes the pointer through to the
// web views under it (its contains): over what shows of a page, the last
// placed on top, but where native UI covers it or a rounded corner cuts it
// off, and never over a closed web view.
func TestWebViewAt(t *testing.T) {
	under, over, closed := &window{}, &window{}, &window{closed: true}
	s := &surface{placed: []platform.WebViewPlacement{
		{
			WebView: under,
			Frame:   platform.RectF{X: 10, Y: 20, W: 60, H: 40},
			// Partly scrolled out: the clip is what shows of the frame.
			Clip:   platform.RectF{X: 10.5, Y: 20, W: 59.5, H: 40},
			Covers: []platform.RectF{{X: 30.5, Y: 30, W: 10, H: 5}},
		},
		{
			// A page 120 by 80 shown at half its size, its corners rounded
			// by 20 of its DIPs but the bottom-left one.
			WebView: over,
			Frame:   platform.RectF{X: 60, Y: 20, W: 60, H: 40}, Clip: platform.RectF{X: 60, Y: 20, W: 60, H: 40},
			Width: 120, Height: 80, Radii: [4]float64{20, 20, 20, 0},
		},
		{WebView: closed, Frame: platform.RectF{X: 0, Y: 70, W: 10, H: 10}, Clip: platform.RectF{X: 0, Y: 70, W: 10, H: 10}},
	}}
	for _, c := range []struct {
		x, y float64
		want *window
	}{
		{0, 0, nil},         // the content around the pages
		{10.2, 30, nil},     // scrolled out
		{11, 30, under},     // the page
		{35, 34, nil},       // a cover over it
		{41, 34, under},     // past the cover
		{60.5, 20.5, under}, // cut off by the top-left corner of the page on top
		{65, 25, over},      // inside its curve, over the page under it
		{60.5, 59.5, over},  // the bottom-left corner is square
		{119.5, 59.5, nil},  // the bottom-right is round
		{5, 75, nil},        // a closed web view
	} {
		if got := s.webViewAt(c.x, c.y); got != c.want {
			t.Errorf("webViewAt(%v, %v) = %p, want %p", c.x, c.y, got, c.want)
		}
	}
}

// TestPlaceWebViewsShowsBeforeSizing checks that placeWebViews makes a hidden
// clip visible before calling gtk_widget_set_size_request: GTK ignores resize
// queues on hidden widgets, which otherwise leaves the clip at its old size.
func TestPlaceWebViewsShowsBeforeSizing(t *testing.T) {
	savedGetVisible := gtkWidgetGetVisible
	savedSetVisible := gtkWidgetSetVisible
	savedFixedMove := gtkFixedMove
	savedSizeRequest := gtkWidgetSetSizeRequest
	savedOpacity := gtkWidgetSetOpacity
	savedQueueDraw := gtkWidgetQueueDraw
	t.Cleanup(func() {
		gtkWidgetGetVisible = savedGetVisible
		gtkWidgetSetVisible = savedSetVisible
		gtkFixedMove = savedFixedMove
		gtkWidgetSetSizeRequest = savedSizeRequest
		gtkWidgetSetOpacity = savedOpacity
		gtkWidgetQueueDraw = savedQueueDraw
	})

	visible := false
	var sizedWhileHidden bool
	var gotW, gotH int32
	gtkWidgetGetVisible = func(ptr) bool { return visible }
	gtkWidgetSetVisible = func(_ ptr, v bool) { visible = v }
	gtkFixedMove = func(ptr, ptr, float64, float64) {}
	gtkWidgetSetSizeRequest = func(_ ptr, w, h int32) {
		if !visible {
			sizedWhileHidden = true
		}
		gotW, gotH = w, h
	}
	gtkWidgetSetOpacity = func(ptr, float64) {}
	gtkWidgetQueueDraw = func(ptr) {}

	host := &window{}
	v := &window{host: host, clip: 1, web: 2}
	host.webViews = []*window{v}
	s := &surface{
		w:    host,
		web:  3,
		area: 4,
		placed: []platform.WebViewPlacement{{
			WebView: v,
			Frame:   platform.RectF{X: 20, Y: 20, W: 800, H: 600},
			Clip:    platform.RectF{X: 20, Y: 20, W: 800, H: 600},
			Opacity: 1,
		}},
	}
	s.placeWebViews()
	if !visible {
		t.Error("clip was not shown")
	}
	if sizedWhileHidden {
		t.Error("gtk_widget_set_size_request was called while clip was still hidden")
	}
	if gotW != 800 || gotH != 600 {
		t.Errorf("size request = %dx%d, want 800x600", gotW, gotH)
	}
}
