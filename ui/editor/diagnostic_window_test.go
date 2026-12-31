package editor

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func TestDiagnosticsInView(t *testing.T) {
	ds := []Diagnostic{
		{Start: 0, End: 2},
		{Start: 3, End: 12, Message: "crosses start"},
		{Start: 7, End: 8},
		{Start: 10, End: 10, Message: "start boundary"},
		{Start: 12, End: 20},
		{Start: 20, End: 20, Message: "end boundary"},
		{Start: 22, End: 23},
	}
	// Interior nonoverlapping records may remain, but the scan must
	// keep every intersecting record in its original order.
	want := ds[1:6]
	if got := diagnosticsInView(ds, 10, 20); !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got := diagnosticsInView(ds, 24, 30); len(got) != 0 {
		t.Fatalf("outside window: %+v", got)
	}
	if got := diagnosticsInView(ds, 0, 30); !slices.Equal(got, ds) {
		t.Fatal("all diagnostics should remain")
	}
}

func TestDiagnosticsForLine(t *testing.T) {
	ed := editor{}
	ed.diags = []Diagnostic{{Start: 0, End: 1}, {Start: 20, End: 21}, {Start: 22, End: 23}, {Start: 30, End: 31}}
	f := frame{first: 2, last: 3, diagSource: ed.diags, diagVersion: ed.view.version, diags: diagnosticsInView(ed.diags, 20, 23)}
	if got := ed.diagnosticsForLine(&f, 2); !slices.Equal(got, ed.diags[1:3]) {
		t.Fatal("wrong diagnostic window")
	}
	if got := ed.diagnosticsForLine(&f, 1); !slices.Equal(got, ed.diags) {
		t.Fatal("sticky header excluded")
	}
	// Replacing diagnostics after prepare must not use the old window.
	ed.diags = slices.Clone(ed.diags)
	ed.diags[0].Start, ed.diags[0].End = 20, 20
	if got := ed.diagnosticsForLine(&f, 2); !slices.Equal(got, ed.diags) {
		t.Fatal("new diagnostic list excluded")
	}
	// Edits can move diagnostics without changing the slice.
	f.diagSource = ed.diags
	ed.view.version++
	if got := ed.diagnosticsForLine(&f, 2); !slices.Equal(got, ed.diags) {
		t.Fatal("moved diagnostics excluded")
	}
}

// A spanning diagnostic can keep a large run of expired, shorter
// diagnostics between the retained endpoints.
func TestDiagnosticsSpanningWindow(t *testing.T) {
	ds := []Diagnostic{{Start: 0, End: 2000, Message: "spanning"}}
	for i := 1; i < 1000; i++ {
		ds = append(ds, Diagnostic{Start: i, End: i})
	}
	ds = append(ds, Diagnostic{Start: 1000, End: 1000, Severity: SeverityWarning},
		Diagnostic{Start: 1000, End: 1000, Severity: SeverityError},
		Diagnostic{Start: 1200, End: 1200}, Diagnostic{Start: 1201, End: 1201})
	got := diagnosticsInView(ds, 1000, 1200)
	var matching []Diagnostic
	for _, d := range got {
		if d.End >= 1000 && d.Start <= 1200 {
			matching = append(matching, d)
		}
	}
	want := []Diagnostic{ds[0], ds[1000], ds[1001], ds[1002]}
	if len(got) != len(want) || !slices.Equal(matching, want) {
		t.Fatalf("got %+v, want %+v", matching, want)
	}
}

func TestDiagnosticsFrameWindow(t *testing.T) {
	var source strings.Builder
	source.WriteString("package test\nfunc f() {\n")
	for range 120 {
		source.WriteString("\tif true {\n\t\tprintln(\"long line for wrapping wrapping wrapping wrapping wrapping wrapping\")\n\t}\n\n")
	}
	source.WriteString("}\n")
	text := source.String()
	st := &State{Buffer: NewBuffer(text), SoftWrap: true}
	st.Buffer.SetLanguage(LanguageNamed("go"))
	tt := newViewTest(st, 420, 300)
	defer tt.Close()
	tt.Frame()
	v := st.Buffer.Version()
	var ds []Diagnostic
	for i := 0; i < len(text); i += 5 {
		ds = append(ds, Diagnostic{Start: i, End: i + 2, Severity: Severity(i % 4)})
	}
	ds = append(ds, Diagnostic{Start: 0, End: len(text)}, Diagnostic{Start: 0, End: 0})
	st.SetDiagnostics(v, ds)
	check := func() {
		t.Helper()
		tt.Frame()
		ed := &st.ed
		f := &ed.frame
		for line := f.first; line <= f.last; line++ {
			if line >= ed.view.text.LineCount() {
				break
			}
			a, b := ed.view.text.LineStart(line), ed.view.text.LineEnd(line)
			var full, filtered []Diagnostic
			for _, d := range ed.diags {
				if d.End >= a && d.Start <= b {
					full = append(full, d)
				}
			}
			for _, d := range ed.diagnosticsForLine(f, line) {
				if d.End >= a && d.Start <= b {
					filtered = append(filtered, d)
				}
			}
			if !slices.Equal(full, filtered) {
				t.Fatalf("line %d: matching diagnostics changed", line)
			}
			g := ed.view.heights.geometry(line)
			key := ed.rowKey(line, g)
			window := f.diags
			f.diags = ed.diags
			fullKey := ed.rowKey(line, g)
			f.diags = window
			if key != fullKey {
				t.Fatalf("line %d: row key changed", line)
			}
		}
	}
	st.ScrollTo(80)
	check()
	st.Fold(82)
	if !slices.Contains(st.Folded(), 82) {
		t.Fatal("expected folded lines")
	}
	check()
	st.ScrollTo(220)
	check()
	st.Buffer.Edit(Edit{0, 36, "package test\n"})
	check()
	st.SetDiagnostics(v, ds) // Late diagnostics, remapped through the edit.
	check()
	st.SetDiagnostics(st.Buffer.Version(), nil)
	check()
}

func TestDiagnosticsWindowRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(2026, 1231))
	for range 1000 {
		ds := make([]Diagnostic, rng.IntN(1025))
		for i := range ds {
			ds[i] = Diagnostic{Start: rng.IntN(2000), End: rng.IntN(2000), Severity: Severity(i % 4)}
		}
		a, b := rng.IntN(2000), rng.IntN(2000)
		var want, got []Diagnostic
		for _, d := range ds {
			if d.End >= a && d.Start <= b {
				want = append(want, d)
			}
		}
		for _, d := range diagnosticsInView(ds, a, b) {
			if d.End >= a && d.Start <= b {
				got = append(got, d)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatal("diagnostic order or membership changed")
		}
	}
}
