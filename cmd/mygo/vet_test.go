package main

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVetJSON(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles programs")
	}
	const badPrintf = "package lib\nimport \"fmt\"\nfunc F() { fmt.Printf(\"%d\", \"text\") }\n"
	const selfAssignment = "func G(x int) { x = x }\n"
	for _, tc := range []struct {
		name       string
		files      map[string]string
		wantGo     []string
		wantGoFix  bool
		wantUI     bool
		buildError bool
	}{
		{name: "clean", files: map[string]string{
			"main.go": "package main\nfunc main() {}\n",
		}},
		{name: "both checks", files: map[string]string{
			"main.go":     "package main\nimport \"github.com/egoist/mygo/ui\"\nvar saved = ui.Box()\nfunc main() { _ = saved }\n",
			"a/a.go":      badPrintf + selfAssignment,
			"b/b.go":      badPrintf,
			"b/b_test.go": "package lib\nimport (\"fmt\"; \"testing\")\nfunc TestExample(t *testing.T) { fmt.Printf(\"%d\", \"test\") }\n",
		}, wantGo: []string{"a.go", "b.go", "b_test.go"}, wantGoFix: true, wantUI: true},
		{name: "Go findings alone", files: map[string]string{
			"a/a.go": badPrintf,
		}, wantGo: []string{"a.go"}},
		{name: "native UI findings alone", files: map[string]string{
			"main.go": "package main\nimport \"github.com/egoist/mygo/ui\"\nvar saved = ui.Box()\nfunc main() { _ = saved }\n",
		}, wantUI: true},
		{name: "failed build", files: map[string]string{
			"main.go": "package main\nfunc main() { missing() }\n",
		}, buildError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := testModule(t, tc.files)
			var stdout, stderr bytes.Buffer
			err := vet([]string{"-json", dir}, &stdout, &stderr)
			if tc.buildError {
				if err == nil || stdout.Len() != 0 || !strings.Contains(stderr.String(), "undefined: missing") {
					t.Fatalf("error = %v, stdout = %q, stderr = %q", err, &stdout, &stderr)
				}
				return
			}
			if wantError := tc.wantUI || len(tc.wantGo) != 0; (err != nil) != wantError || stderr.Len() != 0 {
				t.Fatalf("error = %v, want error = %v, stderr = %q", err, wantError, &stderr)
			}
			var report vetReport
			if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
				t.Fatalf("invalid report: %v\n%s", err, &stdout)
			}
			if report.SchemaVersion != 1 || report.Go == nil || report.NativeUI == nil {
				t.Fatalf("missing schema version or arrays: %s", &stdout)
			}
			found := map[string]bool{}
			suggestedFix := false
			for _, pkg := range report.Go {
				for path, analyzers := range pkg {
					if path == "example.com/app/a" {
						suggestedFix = bytes.Contains(analyzers["assign"], []byte(`"suggested_fixes"`))
					}
					var findings []struct {
						Posn, End, Message string
					}
					if err := json.Unmarshal(analyzers["printf"], &findings); err != nil {
						t.Fatalf("missing printf findings: %s", &stdout)
					}
					for _, d := range findings {
						if d.End == "" || !strings.Contains(d.Message, "wrong type string") {
							t.Fatalf("incomplete Go diagnostic: %+v", d)
						}
						for _, file := range tc.wantGo {
							if strings.Contains(d.Posn, file+":") {
								found[file] = true
							}
						}
					}
				}
			}
			for _, file := range tc.wantGo {
				if !found[file] {
					t.Errorf("missing Go vet finding for %s: %s", file, &stdout)
				}
			}
			if len(tc.wantGo) == 0 && len(report.Go) != 0 {
				t.Errorf("unexpected Go vet findings: %s", &stdout)
			}
			if suggestedFix != tc.wantGoFix {
				t.Errorf("suggested fix present = %t, want %t: %s", suggestedFix, tc.wantGoFix, &stdout)
			}
			if tc.wantUI {
				if len(report.NativeUI) != 1 {
					t.Fatalf("want one native UI diagnostic: %s", &stdout)
				}
				d := report.NativeUI[0]
				if d.Package != "example.com/app" || filepath.Base(d.File) != "main.go" || d.Line != 3 || d.Column != 13 ||
					!strings.Contains(d.Message, "ui.Box made in package initialization") {
					t.Errorf("unexpected native UI diagnostic: %+v", d)
				}
			} else if len(report.NativeUI) != 0 {
				t.Errorf("unexpected native UI diagnostics: %s", &stdout)
			}
		})
	}
}

// TestVetCgo checks the native UI of packages with cgo files (#378):
// what those files declare is defined, and they are checked too.
func TestVetCgo(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles programs")
	}
	if out, err := exec.Command("go", "env", "CGO_ENABLED", "CC").Output(); err != nil {
		t.Fatal(err)
	} else if env := strings.Fields(string(out)); len(env) < 2 || env[0] != "1" {
		t.Skip("cgo is disabled")
	} else if _, err := exec.LookPath(env[1]); err != nil {
		t.Skip("no C compiler")
	} else if out, err := exec.Command("go", "build", "runtime/cgo").CombinedOutput(); err != nil {
		// A compiler for another architecture, as the x64 GCC of a
		// Windows ARM64 runner, can't build cgo.
		t.Skipf("cgo does not build: %v\n%s", err, out)
	}
	answer := "package main\n\n// int answer(void) { return 42; }\nimport \"C\"\n\nfunc answer() int { return int(C.answer()) }\n"
	for _, tt := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{name: "clean", files: map[string]string{
			"main.go":   "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(answer()) }\n",
			"answer.go": answer,
		}},
		{name: "stored element", files: map[string]string{
			"main.go":   "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(answer(), saved) }\n",
			"answer.go": strings.Replace(answer, "import \"C\"\n", "import \"C\"\n\nimport \"github.com/egoist/mygo/ui\"\n\nvar saved = ui.Box()\n", 1),
		}, want: "1 native UI issue(s)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := ""
			if err := runVet([]string{testModule(t, tt.files)}); err != nil {
				got = err.Error()
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// TestVetPGO checks an app whose main package has a profile (#2673): go
// list names the packages built for it "path [main]", and vet finds their
// exports by their import paths.
func TestVetPGO(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles programs")
	}
	dir := testModule(t, map[string]string{
		"main.go":      "package main\n\nimport \"github.com/egoist/mygo/ui\"\n\nvar saved = ui.Box()\n\nfunc main() { _ = saved }\n",
		"default.pgo":  "",                                                  // an empty profile is a valid one
		"util/util.go": "package util\n\nfunc Answer() int { return 42 }\n", // ui is a dependency of main alone
	})
	got := ""
	if err := runVet([]string{dir}); err != nil {
		got = err.Error()
	}
	if want := "1 native UI issue(s)"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestVetPerfAndStrict(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles programs")
	}
	const perfOnly = `package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

func view() {
	n := ui.NewSignal(0)
	ui.Text(func() string { return fmt.Sprintf("%d", n.Get()) })
}

func main() { ui.View(view) }
`
	const bothErrAndPerf = `package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

var saved = ui.Box()

func view() {
	_ = saved
	n := ui.NewSignal(0)
	ui.Text(func() string { return fmt.Sprintf("%d", n.Get()) })
}

func main() { ui.View(view) }
`

	perfOnlyDir := testModule(t, map[string]string{"main.go": perfOnly})
	bothDir := testModule(t, map[string]string{"main.go": bothErrAndPerf})

	t.Run("default omits perf findings", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := vet([]string{perfOnlyDir}, &stdout, &stderr); err != nil {
			t.Fatalf("default vet failed on perf-only app: %v\nstderr=%s", err, &stderr)
		}
		if stderr.Len() != 0 {
			t.Errorf("expected empty stderr without -perf, got %q", &stderr)
		}
	})

	t.Run("perf warns without failing exit code", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := vet([]string{"-perf", perfOnlyDir}, &stdout, &stderr); err != nil {
			t.Fatalf("vet -perf should warn without failing, got error: %v\nstderr=%s", err, &stderr)
		}
		out := stderr.String()
		if !strings.Contains(out, "finding[PERF04]") || !strings.Contains(out, "hint:") {
			t.Errorf("expected PERF04 finding with hint in stderr, got:\n%s", out)
		}
	})

	t.Run("perf strict fails on findings", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := vet([]string{"-perf", "-strict", perfOnlyDir}, &stdout, &stderr)
		if err == nil || !strings.Contains(err.Error(), "1 native UI performance finding(s)") {
			t.Fatalf("vet -perf -strict err = %v, want 1 native UI performance finding(s)", err)
		}
		if !strings.Contains(stderr.String(), "finding[PERF04]") {
			t.Errorf("expected PERF04 in stderr, got:\n%s", &stderr)
		}
	})

	t.Run("strict alone implies perf", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := vet([]string{"-strict", perfOnlyDir}, &stdout, &stderr)
		if err == nil || !strings.Contains(err.Error(), "1 native UI performance finding(s)") {
			t.Fatalf("vet -strict err = %v, want 1 native UI performance finding(s)", err)
		}
	})

	t.Run("json perf warns with code kind hint and exit 0", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := vet([]string{"-json", "-perf", perfOnlyDir}, &stdout, &stderr); err != nil {
			t.Fatalf("vet -json -perf failed on warnings-only app: %v\nstderr=%s", err, &stderr)
		}
		if stderr.Len() != 0 {
			t.Errorf("unexpected stderr: %q", &stderr)
		}
		var report vetReport
		if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, &stdout)
		}
		if report.SchemaVersion != 1 || len(report.Go) != 0 || len(report.NativeUI) != 1 {
			t.Fatalf("unexpected report: %s", &stdout)
		}
		d := report.NativeUI[0]
		if d.Code != "PERF04" || d.Kind != "finding" || !strings.Contains(d.Hint, "ui.Textf") {
			t.Errorf("unexpected diagnostic metadata: %+v", d)
		}
	})

	t.Run("json perf strict fails on findings", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := vet([]string{"-json", "-perf", "-strict", perfOnlyDir}, &stdout, &stderr)
		if err == nil || err.Error() != "vet reported diagnostics" {
			t.Fatalf("vet -json -perf -strict err = %v, want 'vet reported diagnostics'", err)
		}
		var report vetReport
		if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, &stdout)
		}
		if len(report.NativeUI) != 1 || report.NativeUI[0].Code != "PERF04" || report.NativeUI[0].Kind != "finding" {
			t.Errorf("unexpected report: %s", &stdout)
		}
	})

	t.Run("json default omits perf findings", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := vet([]string{"-json", perfOnlyDir}, &stdout, &stderr); err != nil {
			t.Fatalf("vet -json failed on perf-only app: %v\nstderr=%s", err, &stderr)
		}
		var report vetReport
		if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, &stdout)
		}
		if len(report.Go) != 0 || len(report.NativeUI) != 0 {
			t.Fatalf("expected empty diagnostics without -perf, got %s", &stdout)
		}

		// Default -json on an app with a semantic error must keep the exact
		// pre-perf schema (omitting "kind", "code", and "hint" keys).
		stdout.Reset()
		stderr.Reset()
		err := vet([]string{"-json", bothDir}, &stdout, &stderr)
		if err == nil || err.Error() != "vet reported diagnostics" {
			t.Fatalf("vet -json on bothDir err = %v, want 'vet reported diagnostics'", err)
		}
		var raw struct {
			NativeUI []map[string]any `json:"nativeUI"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &raw); err != nil {
			t.Fatalf("raw unmarshal: %v\n%s", err, &stdout)
		}
		if len(raw.NativeUI) != 1 {
			t.Fatalf("want 1 semantic diagnostic without -perf, got %d: %s", len(raw.NativeUI), &stdout)
		}
		for _, k := range []string{"kind", "code", "hint"} {
			if _, ok := raw.NativeUI[0][k]; ok {
				t.Errorf("default vet -json should omit %q key: %v", k, raw.NativeUI[0])
			}
		}
	})

	t.Run("non-json perf and strict with both error and finding", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := vet([]string{"-perf", bothDir}, &stdout, &stderr)
		if err == nil || err.Error() != "1 native UI issue(s)" {
			t.Fatalf("vet -perf on bothDir err = %v, want '1 native UI issue(s)'", err)
		}
		if !strings.Contains(stderr.String(), "finding[PERF04]") {
			t.Errorf("expected PERF04 warning alongside error in stderr:\n%s", &stderr)
		}

		stdout.Reset()
		stderr.Reset()
		err = vet([]string{"-perf", "-strict", bothDir}, &stdout, &stderr)
		if err == nil || err.Error() != "1 native UI issue(s) and 1 performance finding(s)" {
			t.Fatalf("vet -perf -strict on bothDir err = %v, want '1 native UI issue(s) and 1 performance finding(s)'", err)
		}
	})

	t.Run("json perf with both error and finding fails and tags each kind", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := vet([]string{"-json", "-perf", bothDir}, &stdout, &stderr)
		if err == nil || err.Error() != "vet reported diagnostics" {
			t.Fatalf("vet -json -perf err = %v, want 'vet reported diagnostics'", err)
		}
		var report vetReport
		if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, &stdout)
		}
		if len(report.NativeUI) != 2 {
			t.Fatalf("want 2 diagnostics, got %d: %s", len(report.NativeUI), &stdout)
		}
		var sawError, sawFinding bool
		for _, d := range report.NativeUI {
			switch d.Kind {
			case "error":
				sawError = true
				if d.Code != "" || d.Hint != "" {
					t.Errorf("semantic error should omit code/hint, got %+v", d)
				}
			case "finding":
				sawFinding = true
				if d.Code != "PERF04" || d.Hint == "" {
					t.Errorf("finding should have PERF04 and hint, got %+v", d)
				}
			default:
				t.Errorf("unexpected kind %q in %+v", d.Kind, d)
			}
		}
		if !sawError || !sawFinding {
			t.Errorf("sawError=%t sawFinding=%t, want both true: %s", sawError, sawFinding, &stdout)
		}
		// Verify omitempty truly omits "code" and "hint" keys on the semantic error object.
		var rawReport struct {
			NativeUI []map[string]any `json:"nativeUI"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &rawReport); err != nil {
			t.Fatalf("raw unmarshal: %v", err)
		}
		for _, obj := range rawReport.NativeUI {
			if obj["kind"] == "error" {
				if _, hasCode := obj["code"]; hasCode {
					t.Errorf("semantic error JSON should omit code key: %v", obj)
				}
				if _, hasHint := obj["hint"]; hasHint {
					t.Errorf("semantic error JSON should omit hint key: %v", obj)
				}
			}
		}
	})
}
