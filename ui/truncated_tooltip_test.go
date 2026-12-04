package ui

import (
	"testing"
	"time"
)

func TestTooltipWhenTruncatedFollowsOwnText(t *testing.T) {
	const label = "Long name for these details"
	for _, tc := range []struct {
		name  string
		limit func(Element) Element
	}{
		{"SingleLine", func(e Element) Element { return e.SingleLine() }},
		{"MaxLines", func(e Element) Element { return e.MaxLines(1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			width := float32(70)
			tt, now := clockTester(func(c *context) {
				ctx := makeContext(c)
				Column(ctx).Padding(50).Children(func() {
					tc.limit(Text(ctx, label).Width(width)).TooltipWhenTruncated()
				})
			}, 440, 220)

			count := func(s string) int {
				n := 0
				for _, text := range tt.Texts() {
					if text == s {
						n++
					}
				}
				return n
			}

			text, ok := tt.Find(label)
			if !ok {
				t.Fatal("missing text element")
			}
			if got := count(label); got != 1 {
				t.Fatalf("initial label count = %d, want 1", got)
			}
			tick := ticker(tt, now)
			tt.Move(text.X+10, text.Y+10)
			tick(time.Second)
			if got := count(label); got != 2 {
				t.Fatalf("truncated label count = %d, want 2 with tooltip", got)
			}

			width = 300
			tt.Frame()
			tick(time.Second)
			if got := count(label); got != 1 {
				t.Fatalf("fitting label count = %d, want 1 without tooltip", got)
			}

			width = 70
			tt.Frame()
			tick(time.Second)
			if got := count(label); got != 2 {
				t.Fatalf("re-truncated label count = %d, want 2 with tooltip", got)
			}
		})
	}
}

func TestTooltipWhenTruncatedIgnoresInnerText(t *testing.T) {
	const label = "Export everything to a folder"
	tt, now := clockTester(func(c *context) {
		ctx := makeContext(c)
		Button(ctx, label).Width(40).TooltipWhenTruncated()
	}, 200, 100)
	text, ok := tt.Find(label)
	if !ok {
		t.Fatal("missing button label")
	}
	tt.Move(text.X+1, text.Y+1)
	ticker(tt, now)(time.Second)
	count := 0
	for _, s := range tt.Texts() {
		if s == label {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("button added a tooltip for inner text: %q", tt.Texts())
	}
}
