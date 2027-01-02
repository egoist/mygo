package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/text"
	"github.com/egoist/mygo/style"
)

// A window whose text engine starts lazily during paint — inside a Canvas,
// a cached layer, or when a previously glyphless leaf starts drawing text —
// must populate Scene.Text on both the sub-scene and the window scene.
func TestLazyTextParamsPopulatedOnSubscenesAndPatch(t *testing.T) {
	t.Run("Canvas starting text engine", func(t *testing.T) {
		sys := text.New()
		defer sys.CloseEngine()
		cv := NewCanvas(120, 40)
		tt := testerOn(sys, func() {
			Box().Style(style.Width(120), style.Height(40)).Draw(func(p *Painter, r Rect) {
				cv.Draw(p, func(cp *Painter) {
					lay := cp.ShapeText("Hi", style.Of(style.FontSize(14)), 0)
					cp.Text(lay, 4, 4, style.RGB(0, 0, 0))
				})
				p.Image(cv.Bitmap(), r, 0)
			})
		}, 120, 40)
		defer tt.Close()
		want := sys.TextParams()
		if got := cv.img.Scene.Text; got != want {
			t.Fatalf("canvas Scene.Text = %+v, want %+v", got, want)
		}
		if got := tt.scene().Text; got != want {
			t.Fatalf("window Scene.Text = %+v, want %+v", got, want)
		}
	})

	t.Run("Cache layer starting text engine", func(t *testing.T) {
		sys := text.New()
		defer sys.CloseEngine()
		var cached Element
		tt := testerOn(sys, func() {
			cached = Box().Style(style.Width(120), style.Height(40)).Cache().Draw(func(p *Painter, r Rect) {
				lay := p.ShapeText("Hi", style.Of(style.FontSize(14)), 0)
				p.Text(lay, 4, 4, style.RGB(0, 0, 0))
			})
		}, 120, 40)
		defer tt.Close()
		want := sys.TextParams()
		fx, _ := tt.e.ext[cached.node()].more.fx.(*effectState)
		if fx == nil || fx.img == nil {
			t.Fatal("expected cached effect layer")
		}
		if got := fx.img.Scene.Text; got != want {
			t.Fatalf("cached layer Scene.Text = %+v, want %+v", got, want)
		}
		if got := tt.scene().Text; got != want {
			t.Fatalf("window Scene.Text = %+v, want %+v", got, want)
		}
	})

	t.Run("tryPatchPaint from glyphless frame to text", func(t *testing.T) {
		sys := text.New()
		defer sys.CloseEngine()
		label := NewSignal("")
		tt := testerOn(sys, func() {
			Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.RGB(255, 255, 255))).Children(func() {
				Box().Style(style.Width(100), style.Height(20), style.Background(style.RGB(230, 230, 230)))
				Text(label).Style(style.FontSize(14), style.TextColor(style.RGB(0, 0, 0)))
			})
		}, 200, 80)
		defer tt.Close()
		label.Set("Hello")
		tt.Frame()
		if bad := sceneMisfit(tt.scene()); bad != "" {
			t.Fatalf("scene misfit after glyphless-to-text update: %s", bad)
		}
		if got, want := tt.scene().Text, sys.TextParams(); got != want {
			t.Fatalf("window Scene.Text = %+v, want %+v", got, want)
		}
	})
}
