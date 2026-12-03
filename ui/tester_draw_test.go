package ui

import (
	"bytes"
	"testing"
	"time"
)

// movingShape strokes a curve that bends with the clock, drawn as a mask,
// a new one at each time, and asks to be painted again.
func movingShape(p *Painter, r Rect, start time.Time) {
	n := float32(p.Now().Sub(start).Milliseconds() % 40)
	var path Path
	path.MoveTo(r.X, r.Y+r.H).CubeTo(r.X+r.W/3, r.Y+n, r.X+2*r.W/3, r.Y+r.H-n, r.X+r.W, r.Y)
	p.StrokePath(&path, 3, RGB(0, 150, 0))
	p.AnimationFrame()
}

// drawsView is the demo after what frames draw in more than one pass: a
// subtree kept in a layer (Cache), a blurred box, a canvas drawn once, a
// drawing that moves with the clock and is painted again without building
// the view, and a box that fades as the check box is ticked.
func drawsView(d *demo, start time.Time) func(c *context) {
	cv, drawn := NewCanvas(200, 100), false
	return func(c *context) {
		coreRow(c).Fill().Children(func() {
			coreColumn(c).Width(160).Padding(8).Gap(8).Children(func() {
				coreBox(c).Size(140, 40).Radius(8).Background(RGB(250, 220, 120)).Shadow(0, 2, 8, 0, RGBA(0, 0, 0, 0.3)).Cache().Children(func() {
					coreText(c, "Kept in a layer")
				})
				coreBox(c).Size(140, 30).Background(RGB(40, 120, 250)).Blur(3)
				coreBox(c).Size(140, 70).Draw(func(p *Painter, r Rect) {
					if !drawn {
						drawn = true
						cv.Draw(p, func(cp *Painter) { canvasShape(cp, 0, RGB(200, 0, 0)) })
					}
					p.Image(cv.Bitmap(), r, FillBox)
				})
				coreBox(c).Size(140, 60).Draw(func(p *Painter, r Rect) { movingShape(p, r, start) })
				fade := coreBox(c).Key("fade").Size(140, 30).Background(RGB(120, 0, 160))
				target := float32(1)
				if d.agree {
					target = 0.2
				}
				fade.Opacity(fade.AnimateTo("opacity", target, Smooth))
			})
			d.view(c)
		})
	}
}

// drawsSteps drives tt through input, frames painted again as the clock
// moves, and a change of appearance, calling read after the steps a test
// reads pixels at.
func drawsSteps(t *testing.T, tt *Tester, read func(step string)) {
	t.Helper()
	tt.SetScale(2)
	read("the first frame")
	r, _ := tt.Find("Increment")
	tt.Move(r.X+5, r.Y+5)
	read("hovering a button")
	if err := tt.Click("Increment"); err != nil {
		t.Fatal(err)
	}
	read("a click")
	if err := tt.Click("I agree"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(120 * time.Millisecond)
	read("frames as the clock moves")
	in, _ := tt.Find("I agree")
	tt.ClickAt(in.X+20, in.Y+in.H/2+40)
	tt.Type("Ada")
	tt.Advance(50 * time.Millisecond)
	read("typing")
	tt.SetDark(true)
	read("the dark appearance")
	tt.Advance(time.Second)
	read("a second later")
}

// TestDrawOnReadDrawsWhatEachFrameDoes drives two Testers alike, one
// drawing each frame as it is presented and one drawing it as Image reads
// it: each read finds the same pixels, though the frames between drew
// canvases and layers, and masks for their frame alone.
func TestDrawOnReadDrawsWhatEachFrameDoes(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var want [][]byte
	each := newDemo()
	eager := coreNewTesterWith(drawsView(each, start), 820, 600, TesterOptions{Now: start})
	drawsSteps(t, eager, func(string) { want = append(want, eager.Image().Pix) })
	read := newDemo()
	tt := coreNewTesterWith(drawsView(read, start), 820, 600, TesterOptions{Now: start, DrawOnRead: true})
	i := 0
	drawsSteps(t, tt, func(step string) {
		if got := tt.Image().Pix; !bytes.Equal(got, want[i]) {
			t.Errorf("after %s, the frame read differs from the one drawn as presented", step)
		}
		i++
	})
}

// TestDrawOnReadDrawsNothingUnread drives a Tester that draws as Image
// reads through the same steps without reading: it draws no frame, then
// draws the last as Image reads it, as often as it does, keeping none of
// its pixels after.
func TestDrawOnReadDrawsNothingUnread(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	eager := coreNewTesterWith(drawsView(newDemo(), start), 820, 600, TesterOptions{Now: start})
	drawsSteps(t, eager, func(string) {})
	if eager.h.img.Image.Pix == nil {
		t.Fatal("a Tester drawing each frame drew none")
	}
	tt := coreNewTesterWith(drawsView(newDemo(), start), 820, 600, TesterOptions{Now: start, DrawOnRead: true})
	drawsSteps(t, tt, func(string) {})
	if tt.h.img.Image.Pix != nil {
		t.Error("a frame no test read was drawn")
	}
	want := eager.Image()
	for i := range 2 {
		if got := tt.Image(); got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("read %d of the last frame differs from the one drawn as presented", i+1)
		}
		if tt.h.img.Image.Pix != nil {
			t.Errorf("read %d keeps the frame's pixels", i+1)
		}
	}
}

func newDemo() *demo { return &demo{choice: "a", size: "Medium", volume: 40} }
