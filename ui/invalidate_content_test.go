package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

type countingFill struct{ calls int }

func (m *countingFill) PaintMaterial(p *Painter, r Rect, _ [4]float32) {
	m.calls++
	p.Fill(r, style.RGB(255, 255, 255), 0)
}

func TestInvalidateContent(t *testing.T) {
	for _, kind := range []string{"plain", "group", "cache", "nested", "frozen"} {
		t.Run(kind, func(t *testing.T) {
			var el Element
			ink := style.RGB(220, 30, 40)
			calls := 0
			m := new(countingFill)
			tt := NewTester(func() {
				outer := Column()
				if kind == "nested" {
					outer.Cache()
				}
				outer.Children(func() {
					el = Box().Style(style.Width(60), style.Height(40)).Material(m)
					switch kind {
					case "group":
						el.Style(style.Opacity(.5))
					case "cache", "nested":
						el.Cache()
					case "frozen":
						el.c.e.setSlideLayer(el.id, true, true)
					}
					el.Draw(func(p *Painter, r Rect) { calls++; p.Fill(r, ink, 0) })
					el.Children(func() { Box().Style(style.Width(8), style.Height(8), style.Background(style.RGB(0, 0, 0))) })
				})
			}, 80, 60)
			defer tt.Close()
			tt.Advance(time.Second)
			before := tt.Image().RGBAAt(24, 20)
			if calls == 0 || m.calls == 0 {
				t.Fatal("missing initial paint")
			}
			calls, m.calls = 0, 0
			ink = style.RGB(30, 80, 230)
			if kind != "plain" {
				el.Repaint()
				tt.Frame()
				if calls != 0 || m.calls != 0 || tt.Image().RGBAAt(24, 20) != before {
					t.Fatal("Repaint discarded cached content")
				}
			}
			measured := tt.Stats().Measured
			el.InvalidateContent()
			tt.Frame()
			after := tt.Image().RGBAAt(24, 20)
			if tt.Stats().Measured != measured {
				t.Error("requested layout")
			}
			if kind == "frozen" {
				if before != after || calls != 0 {
					t.Error("lost frozen snapshot")
				}
				el.c.e.setSlideLayer(el.id, false, false)
				tt.Frame()
				after = tt.Image().RGBAAt(24, 20)
			}
			if calls == 0 || m.calls == 0 || before == after || after.B <= after.R {
				t.Fatalf("draws %d material %d before %v after %v", calls, m.calls, before, after)
			}
		})
	}
	(Element{}).InvalidateContent()
}
