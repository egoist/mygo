package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

func TestSelectableBoundsAndClear(t *testing.T) {
	const first, last = "Alpha beta", "Gamma delta"
	var doc, paragraph Element
	tt := NewTester(func() {
		ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			doc = Column().Selectable().Style(style.Padding(12), style.Gap(8)).Children(func() {
				Text(first)
				paragraph = Text(last)
				Box().Style(style.Height(300), style.NoShrink(true))
			})
		})
	}, 300, 140)
	if !doc.SelectedTextBounds().Empty() {
		t.Fatal("a new container has selection bounds")
	}
	selectBetween(t, tt, first, 2, last, 5)
	bounds := doc.SelectedTextBounds()
	if bounds.Empty() || bounds.Y >= paragraph.Bounds().Y || bounds.Y+bounds.H <= paragraph.Bounds().Y {
		t.Fatalf("bounds %v do not cover both paragraphs", bounds)
	}
	selectBetween(t, tt, last, 5, first, 2)
	if got := doc.SelectedTextBounds(); got != bounds {
		t.Errorf("reversed selection bounds %v, want %v", got, bounds)
	}
	if got := copied(tt); got != "pha beta\nGamma" {
		t.Fatalf("copied %q", got)
	}
	tt.Scroll(Point{150, 100}, 0, 200)
	if got := doc.SelectedTextBounds(); !got.Empty() {
		t.Errorf("offscreen selection bounds %v", got)
	}
	if len(doc.SelectedTexts()) != 2 {
		t.Fatal("scrolling changed the selection")
	}
	tt.SetClipboard("kept")
	tt.e.handle(doc.ClearTextSelection)
	tt.Frame()
	if len(doc.SelectedTexts()) != 0 || !doc.SelectedTextBounds().Empty() || tt.Command("copy") || tt.Clipboard() != "kept" {
		t.Fatal("clearing did not drop the selection without copying")
	}
}

func TestClearTextSelectionDuringEdgeScroll(t *testing.T) {
	var doc Element
	tt := NewTester(func() {
		ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			doc = Column().Selectable().Children(func() {
				Text("First paragraph")
				for range 40 {
					Text("More text")
				}
			})
		})
	}, 300, 120)
	from := textAt(t, tt, "First paragraph", 0)
	to := Point{100, 119}
	tt.PressButton(from, 0, 1)
	tt.MoveTo(to)
	if !doc.Selecting() || len(doc.SelectedTexts()) == 0 {
		t.Fatal("the drag did not start selecting")
	}
	tt.e.handle(doc.ClearTextSelection)
	tt.Advance(time.Second)
	tt.MoveTo(Point{100, 115})
	tt.ReleaseButton(to, 0)
	if doc.Selecting() || len(doc.SelectedTexts()) != 0 {
		t.Fatal("the cancelled drag revived the selection")
	}
}

func TestSelectableTextStandaloneBoundsAndClear(t *testing.T) {
	const s = "Alpha beta\nGamma delta"
	var el Element
	tt := NewTester(func() {
		el = Text(s).Selectable()
	}, 300, 140)
	if !el.SelectedTextBounds().Empty() {
		t.Fatal("a new text has selection bounds")
	}
	from, to := textAt(t, tt, s, 2), textAt(t, tt, s, 14)
	tt.PressButton(from, 0, 1)
	tt.MoveTo(to)
	if !el.Selecting() || el.SelectedTextBounds().Empty() {
		t.Fatalf("expected active selection and bounds, got selecting=%v bounds=%v", el.Selecting(), el.SelectedTextBounds())
	}
	tt.SetClipboard("kept")
	tt.e.handle(el.ClearTextSelection)
	tt.Frame()
	if el.Selecting() || !el.SelectedTextBounds().Empty() || tt.Command("copy") || tt.Clipboard() != "kept" {
		t.Fatalf("clearing standalone text failed: selecting=%v bounds=%v clip=%q", el.Selecting(), el.SelectedTextBounds(), tt.Clipboard())
	}
	tt.MoveTo(textAt(t, tt, s, 18))
	tt.ReleaseButton(to, 0)
	if el.Selecting() || !el.SelectedTextBounds().Empty() {
		t.Fatal("the cancelled standalone drag revived the selection")
	}
}
