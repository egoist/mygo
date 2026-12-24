package text

import (
	"fmt"
	"sort"
	"strings"
)

// Diagnostics of a flaky test, not to be merged.

// DiagLayouts returns the glyphs of every layout kept, by what was laid out.
func (s *System) DiagLayouts() map[string][]Glyph {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]Glyph{}
	for c := s.oldest; c != nil; c = c.next {
		key := fmt.Sprintf("%+q", fmt.Sprintf("%+v", c.layout.Params))
		var gs []Glyph
		for i := range c.layout.Lines {
			gs = append(gs, c.layout.Lines[i].Glyphs...)
		}
		out[key] = gs
	}
	return out
}

// DiagState tells what the engine has learned of its fonts.
func (s *System) DiagState() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, "system %p frame %d made %d gen %d layouts %d glyphs %d places %d mask %dx%d color %dx%d subpixel %v\n", s, s.frame, s.made, s.gen, s.layoutCount, len(s.glyphs), len(s.places),
		s.MaskAtlas.W, s.MaskAtlas.H, s.ColorAtlas.W, s.ColorAtlas.H, s.subpixel)
	var places []string
	for k, p := range s.places {
		places = append(places, fmt.Sprintf("place %p size %v scale %d subpixel %v: %+v", k.font, k.font.Size, k.scale, k.subpixel, p))
	}
	sort.Strings(places)
	b.WriteString(strings.Join(places, "\n") + "\n")
	if d, ok := s.eng.(interface{ diag() string }); ok {
		b.WriteString(d.diag())
	}
	return b.String()
}

// DiagFont names a font.
func (s *System) DiagFont(f *Font) string {
	if f == nil {
		return "no font"
	}
	return fmt.Sprintf("%p size %v ascent %v descent %v thin %v color %v", f, f.Size, f.Ascent, f.Descent, f.thin, f.color)
}
