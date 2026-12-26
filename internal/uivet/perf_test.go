package uivet

import (
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

func TestDiagnosticFormat(t *testing.T) {
	pos := token.Position{Filename: "app.go", Line: 10, Column: 5}

	// Semantic errors keep the exact pre-perf formatting.
	errDiag := Diagnostic{Position: pos, Message: "made outside a view"}
	if got, want := errDiag.String(), "app.go:10:5: made outside a view"; got != want {
		t.Errorf("KindError String() = %q, want %q", got, want)
	}
	if errDiag.Kind != KindError || errDiag.Kind.String() != "error" {
		t.Errorf("default Kind = %v (%q), want KindError (\"error\")", errDiag.Kind, errDiag.Kind.String())
	}

	findingDiag := Diagnostic{
		Position: pos,
		Message:  "slow outer update",
		Code:     "PERF01",
		Kind:     KindFinding,
		Hint:     "call row.Update(...)",
	}
	wantFinding := "app.go:10:5: finding[PERF01]: slow outer update\n\thint: call row.Update(...)"
	if got := findingDiag.String(); got != wantFinding {
		t.Errorf("KindFinding String() = %q, want %q", got, wantFinding)
	}
	if findingDiag.Kind.String() != "finding" {
		t.Errorf("KindFinding.String() = %q, want \"finding\"", findingDiag.Kind.String())
	}

	noteDiag := Diagnostic{
		Position: pos,
		Message:  "informational",
		Code:     "NOTE01",
		Kind:     KindNote,
	}
	if got, want := noteDiag.String(), "app.go:10:5: note[NOTE01]: informational"; got != want {
		t.Errorf("KindNote String() = %q, want %q", got, want)
	}
	if noteDiag.Kind.String() != "note" {
		t.Errorf("KindNote.String() = %q, want \"note\"", noteDiag.Kind.String())
	}
}

func TestPerfCleanTestdata(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles package ui")
	}
	dir := filepath.Join("testdata", "clean")
	var diags []Diagnostic
	if err := CheckWithOptions(dir, []string{"."}, os.Stderr, Options{Perf: true}, func(_ string, d Diagnostic) {
		diags = append(diags, d)
	}); err != nil {
		t.Fatal(err)
	}
	for _, d := range diags {
		t.Errorf("unexpected diagnostic on testdata/clean: %s", d.String())
	}
}

// TestPerfRules checks the packages in testdata/perf against the real ui:
// default Check must emit no perf findings, and CheckWithOptions(Options{Perf: true})
// must match every // want[PERFxx] '...' and // want[ERROR] '...' expectation.
func TestPerfRules(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles package ui")
	}
	root := filepath.Join("testdata", "perf")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var subs []string
	for _, e := range entries {
		if e.IsDir() {
			subs = append(subs, e.Name())
		}
	}
	if len(subs) == 0 {
		t.Fatalf("no test packages found under %s", root)
	}

	// 1. Verify default Check (Options.Perf == false) reports NO perf findings
	//    and keeps exact backwards compatibility on semantic errors.
	defaultDiags := map[string][]Diagnostic{}
	if err := Check(root, []string{"./..."}, os.Stderr, func(pkg string, d Diagnostic) {
		sub := path.Base(pkg)
		defaultDiags[sub] = append(defaultDiags[sub], d)
	}); err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	for sub, list := range defaultDiags {
		for _, d := range list {
			if d.Kind != KindError || d.Code != "" {
				t.Errorf("%s: default Check emitted non-error diagnostic: %+v", sub, d)
			}
		}
		if sub != "compat" && len(list) != 0 {
			t.Errorf("%s: default Check emitted unexpected diagnostics: %+v", sub, list)
		}
	}
	if got := defaultDiags["compat"]; len(got) != 1 || got[0].Kind != KindError || got[0].Code != "" || got[0].Hint != "" {
		t.Errorf("compat default Check = %+v, want 1 plain KindError", got)
	}

	// 2. Verify CheckWithOptions(Options{Perf: true}) matches every `// want`
	//    expectation (both positive hits and zero false positives on negatives).
	gotBySub := map[string][]Diagnostic{}
	if err := CheckWithOptions(root, []string{"./..."}, os.Stderr, Options{Perf: true}, func(pkg string, d Diagnostic) {
		sub := path.Base(pkg)
		gotBySub[sub] = append(gotBySub[sub], d)
	}); err != nil {
		t.Fatalf("CheckWithOptions failed: %v", err)
	}

	for _, sub := range subs {
		t.Run(sub, func(t *testing.T) {
			pkgDir := filepath.Join(root, sub)
			wants := readPerfWants(t, pkgDir)
			got := map[string][]Diagnostic{}
			for _, d := range gotBySub[sub] {
				if d.Kind == KindFinding && d.Hint == "" {
					t.Errorf("%s:%d: finding %s missing Hint", filepath.Base(d.Position.Filename), d.Position.Line, d.Code)
				}
				key := filepath.Base(d.Position.Filename) + ":" + strconv.Itoa(d.Position.Line)
				got[key] = append(got[key], d)
			}
			for key, diags := range got {
				expected := wants[key]
				for _, d := range diags {
					matched := -1
					for i, w := range expected {
						if w.matched {
							continue
						}
						if w.code == d.Code && w.kind == d.Kind && w.re.MatchString(d.Message+" "+d.Hint) {
							matched = i
							break
						}
					}
					if matched < 0 {
						t.Errorf("%s: unexpected diagnostic [%s %s]: %s (hint: %s)", key, d.Kind, d.Code, d.Message, d.Hint)
						continue
					}
					expected[matched].matched = true
				}
			}
			for key, expected := range wants {
				for _, w := range expected {
					if !w.matched {
						t.Errorf("%s: missing expected [%s %s] matching %q", key, w.kind, w.code, w.re)
					}
				}
			}
		})
	}
}

type perfWant struct {
	kind    Kind
	code    string
	re      *regexp.Regexp
	matched bool
}

var perfWantRE = regexp.MustCompile(`want(?:\[(PERF\d{2}|ERROR)\])?\s+'([^']*)'`)

func readPerfWants(t *testing.T, dir string) map[string][]*perfWant {
	t.Helper()
	wants := map[string][]*perfWant{}
	fs := token.NewFileSet()
	pkgs, err := parser.ParseDir(fs, dir, nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			for _, group := range f.Comments {
				for _, c := range group.List {
					matches := perfWantRE.FindAllStringSubmatch(c.Text, -1)
					if len(matches) == 0 {
						continue
					}
					key := filepath.Base(name) + ":" + strconv.Itoa(fs.Position(c.Pos()).Line)
					for _, m := range matches {
						code := m[1]
						kind := KindFinding
						if code == "" || code == "ERROR" {
							code = ""
							kind = KindError
						}
						wants[key] = append(wants[key], &perfWant{
							kind: kind,
							code: code,
							re:   regexp.MustCompile(m[2]),
						})
					}
				}
			}
		}
	}
	return wants
}
