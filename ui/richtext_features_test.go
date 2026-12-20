package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/text"
	"github.com/egoist/mygo/style"
)

// A run's FontFeatures reach the shaper as the run's own, as small caps on
// a few words of a paragraph (#4196): a span dropped them, and its run
// shaped with the text's features.
func TestRichTextRunFeatures(t *testing.T) {
	tt := NewTester(func() {
		RichText(func() {
			Text("Lit ")
			Text("warm light").Style(style.FontFeatures("smcp, c2sc"))
			Text(".")
		}).Label("para")
	}, 600, 100)
	tn := tt.e.ext[tt.find("para")].widget.(*textNode)
	spans := text.DecodeSpans(tn.spanParams())
	type want struct {
		end      int
		features string
	}
	wants := []want{{4, ""}, {14, "smcp, c2sc"}, {15, ""}}
	if len(spans) != len(wants) {
		t.Fatalf("spans %+v, want %d", spans, len(wants))
	}
	for i, w := range wants {
		if sp := spans[i]; sp.End != w.end || sp.Features != w.features {
			t.Errorf("span %d: end %d, features %q; want end %d, features %q", i, sp.End, sp.Features, w.end, w.features)
		}
	}
}

// ShapeRichText makes its runs as a RichText does: a span's features are
// its run's.
func TestShapeRichTextRunFeatures(t *testing.T) {
	look := resolved(style.FontFeatures("smcp"))
	sp := Span{Text: "ab", Style: style.FontFeatures("smcp")}
	if r := sp.run(&look, 2); r.Features != "smcp" {
		t.Errorf("run features %q, want %q", r.Features, "smcp")
	}
	plain := resolved()
	if r := (&Span{Text: "ab"}).run(&plain, 2); r.Features != "" {
		t.Errorf("a span without features: run features %q, want none", r.Features)
	}
}
