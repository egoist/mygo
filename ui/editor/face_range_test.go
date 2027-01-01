package editor

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/internal/text"
)

// The reference scans all runs, as the row layout did before range seeking.
func (v *view) linearRunsWidth(s string, faces []faceRun, a, b int) float32 {
	if len(faces) == 0 {
		return v.widths.width(s[a:b])
	}
	var x float32
	prev := 0
	for _, r := range faces {
		from, to := max(prev, a), min(r.end, b)
		prev = r.end
		switch {
		case from >= to:
		case r.obj > 0:
			x += r.obj * float32(utf8.RuneCountInString(s[from:to]))
		default:
			x += v.widthsOf(r.face).width(s[from:to])
		}
	}
	if from := max(prev, a); from < b {
		x += v.widths.width(s[from:b])
	}
	return x
}

func (v *view) linearSpansIn(s string, faces []faceRun, a, b int) string {
	if len(faces) == 0 {
		return ""
	}
	spans := v.spanScratch[:0]
	styled := false
	runes, prev := 0, 0
	for _, r := range faces {
		from, to := max(prev, a), min(r.end, b)
		prev = r.end
		if from >= to {
			continue
		}
		runes += utf8.RuneCountInString(s[from:to])
		sp := text.Span{End: runes}
		if r.face != 0 && int(r.face) < len(v.faceTable) {
			tf := v.faceTable[r.face]
			sp.Italic = tf.italic
			if tf.bold {
				sp.Weight = v.boldWeight()
			}
			if tf.font != "" {
				sp.Family = tf.font
			}
			if tf.sizeScale > 0 {
				sp.Size = v.style.Size * tf.sizeScale
			}
			if tf.baselineShift != 0 {
				sp.BaselineShift = tf.baselineShift
			}
		}
		if r.obj > 0 {
			// Standing on the baseline as the font does, so that the row's
			// metrics stay the font's.
			sp.ObjectWidth, sp.ObjectHeight, sp.ObjectDescent = r.obj, v.ascent, v.descent
		}
		spans = append(spans, sp)
		styled = styled || r.face != 0 || r.obj > 0
	}
	v.spanScratch = spans
	if !styled {
		return ""
	}
	return text.EncodeSpans(spans)
}

func (v *view) linearSummed(s string, faces []faceRun, a, b int) bool {
	if v.widths.mono <= 0 || !isASCII(s[a:b]) {
		return false
	}
	prev := 0
	for _, r := range faces {
		if r.end > a && prev < b && (r.obj > 0 || r.face != 0 && v.widthsOf(r.face).mono <= 0) {
			return false
		}
		prev = r.end
	}
	return true
}

func TestFaceRunRangeReference(t *testing.T) {
	var v view
	v.setStyle(Font{Family: "monospace", Size: 13}, 0, 1, 4)
	v.faceTable = []tokenFace{{}, {bold: true}, {italic: true}, {font: "sans-serif", sizeScale: .8, baselineShift: 2}}
	rng := rand.New(rand.NewPCG(123, 777))
	samples := []string{strings.Repeat("abcXYZ123", 400), strings.Repeat("a€中🙂 x界 é ", 300)}
	for trial := range 2500 {
		s := samples[trial%len(samples)]
		faces := make([]faceRun, 0, 128)
		end := 0
		for range rng.IntN(150) {
			end += rng.IntN(30)
			if end > len(s) {
				break
			}
			r := faceRun{end: end, face: uint8(rng.IntN(5))}
			if rng.IntN(7) == 0 {
				r.obj = float32(1 + rng.IntN(25))
			}
			faces = append(faces, r)
		}
		a, b := rng.IntN(len(s)+1), rng.IntN(len(s)+1)
		if a > b {
			a, b = b, a
		}
		if math.Float32bits(v.runsWidth(s, faces, a, b)) != math.Float32bits(v.linearRunsWidth(s, faces, a, b)) {
			t.Fatalf("width difference trial %d", trial)
		}
		if v.spansIn(s, faces, a, b) != v.linearSpansIn(s, faces, a, b) {
			t.Fatalf("spans difference trial %d", trial)
		}
		if v.summed(s, faces, a, b) != v.linearSummed(s, faces, a, b) {
			t.Fatalf("summed difference trial %d", trial)
		}
	}
}

// TestFaceRunsIn checks the preceding end as well as overlapping run
// membership. Zero-width runs can matter to summed, even though they
// contribute no width or styled span.
func TestFaceRunsIn(t *testing.T) {
	var faces []faceRun
	for i := range 100 {
		faces = append(faces, faceRun{end: i / 2 * 3, face: uint8(i % 3), obj: float32(i % 7)})
	}
	type entry struct {
		start int
		run   faceRun
	}
	overlaps := func(rs []faceRun, prev, a, b int) []entry {
		var out []entry
		for _, r := range rs {
			if r.end > a && prev < b {
				out = append(out, entry{prev, r})
			}
			prev = r.end
		}
		return out
	}
	for a := 0; a <= 155; a++ {
		for b := a; b <= 155; b++ {
			got, prev := faceRunsIn(faces, a, b)
			if !slices.Equal(overlaps(got, prev, a, b), overlaps(faces, 0, a, b)) {
				t.Fatalf("range %d..%d, preceding end %d", a, b, prev)
			}
		}
	}
}

// An empty range inside an object contributes no width or span, but the
// summed predicate historically rejects it. Preserve that distinction.
func TestFaceEmptyRangeInsideObject(t *testing.T) {
	var v view
	v.widths.mono = 1
	faces := make([]faceRun, 100)
	for i := range faces {
		faces[i].end = (i + 1) * 4
	}
	faces[75].obj = 12
	s := strings.Repeat("byte", 100)
	for _, at := range []int{300, 301, 304} {
		if v.runsWidth(s, faces, at, at) != 0 || v.spansIn(s, faces, at, at) != "" {
			t.Fatalf("empty range at %d contributes a width or span", at)
		}
		if got := v.summed(s, faces, at, at); got != (at != 301) {
			t.Fatalf("summed at %d = %v", at, got)
		}
	}
}
