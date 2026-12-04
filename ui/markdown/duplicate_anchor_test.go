package markdown_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestDuplicateHeadingAnchor(t *testing.T) {
	padding := strings.Repeat("Spacer paragraph.\n\n", 30)
	src := padding + "## Install\n\n" + padding + "## Install\n\n" + padding

	scrollFor := func(anchor string) float32 {
		var scroll ui.ScrollState
		options := markdown.Options{Anchor: anchor}
		ui.NewTester(func(c *ui.Context) {
			c.DisableAnimations()
			ui.Scroll(c).Fill().TrackScroll(&scroll).Children(func() {
				markdown.View(c, src, &options)
			})
		}, 400, 160)
		return scroll.Y
	}

	first, second := scrollFor("#install"), scrollFor("#install-1")
	if first <= 0 || second <= first {
		t.Fatalf("scroll offsets: #install = %g, #install-1 = %g", first, second)
	}

	// A literal suffixed heading can claim a slug before or after a duplicate.
	for _, tc := range []struct {
		headings []string
		anchors  []string
	}{
		{[]string{"Install", "INSTALL!", "Install", "Install-1"}, []string{"install", "install-1", "install-2", "install-1-1"}},
		{[]string{"Install", "Install-1", "Install"}, []string{"install", "install-1", "install-2"}},
	} {
		src = padding + "## " + strings.Join(tc.headings, "\n\n"+padding+"## ") + "\n\n" + padding
		var previous float32
		for _, anchor := range tc.anchors {
			y := scrollFor("#" + anchor)
			if y <= previous {
				t.Fatalf("headings %v: #%s scrolled to %g, want past %g", tc.headings, anchor, y, previous)
			}
			previous = y
		}
	}
}
