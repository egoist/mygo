package ui

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/internal/text"
)

func TestTextRangeBox(t *testing.T) {
	const src = "to @Scout now"
	const start, end, pad = 3, 9, 8
	fill, border := RGB(172, 207, 251), RGB(14, 61, 108)
	for _, kind := range []struct {
		name      string
		multiline bool
	}{{"input", false}, {"area", true}} {
		t.Run(kind.name, func(t *testing.T) {
			draft := src
			styled, masked := false, false
			var input *node
			tt := coreNewTester(func(c *context) {
				input = textInputBase(c, &draft, kind.multiline).Size(280, 80).Padding(10)
				if styled {
					input.TextRanges(TextRange{
						Start: start, End: end, Background: fill, Radius: 4, PaddingX: pad,
						BorderWidth: 1, BorderColor: border,
					})
				}
				if masked {
					input.Password()
				}
			}, 320, 120)
			defer tt.rt.close()
			layout := func() *text.Layout {
				ed := input.st.editor
				if kind.multiline {
					return ed.area.paraLayout(ed, 0)
				}
				return ed.layout
			}
			boxes := func() int {
				n := 0
				for _, op := range tt.h.last.Ops {
					if op.Color == fill.scene() && op.BorderColor == border.scene() && op.Border[0] > 0 && op.Radii[0] > 0 {
						n++
					}
				}
				return n
			}
			plain := layout()
			styled = true
			tt.Frame()
			padded := layout()
			x0, y, h := padded.Caret(start)
			x1, _, _ := padded.Caret(end)
			wantStart, _, _ := plain.Caret(start)
			wantEnd, _, _ := plain.Caret(end)
			if abs32(x0-wantStart) > 0.01 || abs32(x1-wantEnd-2*pad) > 0.01 || abs32(padded.Width-plain.Width-2*pad) > 0.01 {
				t.Fatalf("caret edges %.2f to %.2f and width %.2f, want %.2f to %.2f and %.2f",
					x0, x1, padded.Width, wantStart, wantEnd+2*pad, plain.Width+2*pad)
			}
			if rects := padded.Selection(start, end); len(rects) != 1 || abs32(rects[0].X-x0) > 0.01 || abs32(rects[0].W-(x1-x0)) > 0.01 {
				t.Errorf("selection %v does not cover the box from %.2f to %.2f", rects, x0, x1)
			}
			if n := boxes(); n != 1 {
				t.Fatalf("drew %d styled boxes, want 1", n)
			}

			ed := input.st.editor
			x, y := input.x+ed.originX, input.y+ed.originY+y+h/2
			tt.Press(x+x0+1, y)
			tt.Move(x+x1-1, y)
			tt.Release(x+x1-1, y)
			tt.Command("copy")
			if got := tt.Clipboard(); got != "@Scout" {
				t.Errorf("drag copied %q, want @Scout", got)
			}
			input.SetTextSelection(start, start)
			tt.Frame()
			tt.Key(0, KeyRight)
			if _, got := input.TextAnchorCaret(); got != start+1 {
				t.Errorf("Right landed at %d, want %d", got, start+1)
			}
			tt.Compose("かな", 2)
			if got := boxes(); got != 2 || draft != src {
				t.Errorf("composing drew %d boxes with value %q, want two styled fragments and the original value", got, draft)
			}
			tt.Compose("", 0)
			if !kind.multiline {
				masked = true
				tt.Frame()
				if got := boxes(); got != 0 || layout().Params.Spans != "" {
					t.Errorf("password drew %d boxes with layout spans %q", got, layout().Params.Spans)
				}
				masked = false
			}
			styled = false
			tt.Frame()
			if boxes() != 0 || layout().Width != plain.Width {
				t.Errorf("removing ranges left %d boxes and width %.2f, want width %.2f", boxes(), layout().Width, plain.Width)
			}
		})
	}
}

func TestTextRangeBoxWrap(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("the canvas-free text engine used by Node.js does not wrap")
	}
	for _, name := range []string{"string", "buffer"} {
		t.Run(name, func(t *testing.T) {
			draft := "See a command"
			buf := NewTextBuffer(draft)
			var input *node
			width, styled := float32(300), false
			tt := coreNewTester(func(c *context) {
				if name == "buffer" {
					input = coreTextAreaBufferBase(c, buf)
				} else {
					input = coreTextAreaBase(c, &draft)
				}
				input.Lines(1, 4).Width(width)
				if styled {
					input.TextRanges(TextRange{Start: 6, End: 13, PaddingX: 8})
				}
			}, 320, 220)
			defer tt.rt.close()
			ed := input.st.editor
			width = ed.area.paraLayout(ed, 0).Width + 2
			tt.Frame()
			height := input.h
			styled = true
			tt.Frame()
			wrapped := ed.area.paraLayout(ed, 0)
			if len(wrapped.Lines) <= 1 || input.h <= height {
				t.Fatalf("padded text has %d lines and height %.2f, plain height %.2f", len(wrapped.Lines), input.h, height)
			}
			styled = false
			tt.Frame()
			if input.h != height {
				t.Errorf("height after removing padding is %.2f, want %.2f", input.h, height)
			}
		})
	}
}
