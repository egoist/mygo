package uimigrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGolden migrates testdata/*.input, old examples as they were before
// 1.0 (counter, clipboard, tabs) and files of one of each rewrite, and
// compares with *.golden; go test ./internal/uimigrate -update writes
// them. A file migrated already is left as it was.
func TestGolden(t *testing.T) {
	inputs, err := filepath.Glob("testdata/*.input")
	if err != nil || len(inputs) == 0 {
		t.Fatal("no inputs", err)
	}
	for _, in := range inputs {
		name := strings.TrimSuffix(filepath.Base(in), ".input")
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(in)
			if err != nil {
				t.Fatal(err)
			}
			got, err := File(name+".go", src)
			if err != nil {
				t.Fatal(err)
			}
			golden := strings.TrimSuffix(in, ".input") + ".golden"
			if *update {
				if err := os.WriteFile(golden, got.Source, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if string(got.Source) != string(want) {
				t.Errorf("migrated %s differs from %s:\n%s", in, golden, got.Source)
			}
			if name == "migrated" && got.Changed {
				t.Errorf("1.0 code changed:\n%s", got.Source)
			}
			// Idempotent: once more changes nothing, and lists the same.
			again, err := File(name+".go", got.Source)
			if err != nil {
				t.Fatal(err)
			}
			if again.Changed {
				t.Errorf("a second migration changed %s:\n%s", name, again.Source)
			}
			if strings.Join(again.Notes, "\n") != strings.Join(got.Notes, "\n") {
				t.Errorf("notes differ the second time:\n%q\n%q", got.Notes, again.Notes)
			}
		})
	}
}

// TestFeatures checks what the migration of features.input says it left.
func TestFeatures(t *testing.T) {
	src, err := os.ReadFile("testdata/features.input")
	if err != nil {
		t.Fatal(err)
	}
	got, err := File("features.go", src)
	if err != nil {
		t.Fatal(err)
	}
	out := string(got.Source)
	for _, want := range []string{
		`"github.com/egoist/mygo/style"`, // s is taken in the file
		`func header(title string) ui.Element`,
		`ui.Text(title).Style(ui.Style{FontSize: 20, FontWeight: style.Bold})`,
		`header(s)`,
		`ui.Shortcut(ui.Cmd, ui.KeyN, func() {`,
		`Padding: style.Pad(24, 16, 16, 16)`,
		`Background: style.Palette.Surface`,
		`ui.Textf("%d clicks", a.count).Style(ui.Style{TextColor: style.Palette.TextMuted})`,
		`ui.Text("keyed").Key("k").Style(ui.Style{Width: 120, MinWidth: style.Px(0), Opacity: style.Frac(0.5)})`,
		`Shadow: style.Shadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: style.RGBA(0, 0, 0, 0.2)}`,
		`.PassThrough(true)`,
		`panel.OnPressOutside(func() {`,
		`panel.OverlayShortcut(0, ui.KeyEscape, func() {`,
		`MaxLines: 1, AlignSelf: style.End, Cursor: style.CursorPointer`,
		`ui.Button("+").Style(ui.Style{Width: 44}).OnClick(func() {`,
		`ui.ScrollView().Children(func() {`,
		`ui.ProgressBar(0.5).Style(ui.Style{Width: style.Fill})`,
		`ui.View(func() {`,
		`c := ui.Current()`,
		`var red = style.Hex("#f00")`,
		`ui.TextInput(&a.draft).Placeholder("Draft").OnSubmit(func() {`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in:\n%s", want, out)
		}
	}
	notes := strings.Join(got.Notes, "\n")
	for _, want := range []string{
		"a Radius of 0 sets nothing",
		"this handler changes a.count",
		"Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is",
		"ui.TextInput takes a signal in 1.0, not a pointer: keep a.draft",
		"Hovered() is gone",
		".Background is a field of ui.Style now",
		"this loop runs once",
		"ui.Local is gone",
		"ui.Handle is gone",
		"PressedPointer is gone",
		".Draggable takes a *ui.Signal[ui.Point] in 1.0",
	} {
		if !strings.Contains(notes, want) {
			t.Errorf("missing note %q in:\n%s", want, notes)
		}
	}
	if strings.Contains(out, "fmt.Sprintf") {
		t.Errorf("ui.Text(fmt.Sprintf(…)) is ui.Textf:\n%s", out)
	}
}

// TestCounterBuilds builds old examples/counter-native once migrated, with
// the 1.0 ui of this checkout: it needs no hand-work to build. So do
// testdata/layout and testdata/rewrites.
func TestCounterBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles package ui")
	}
	src, err := os.ReadFile("testdata/counter.golden")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mod, err := os.ReadFile(filepath.Join(repo, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	gomod := "module example.com/counter\n\nrequire github.com/egoist/mygo v0.0.0\n\nreplace github.com/egoist/mygo => " + repo + "\n"
	for _, line := range strings.Split(string(mod), "\n") {
		if strings.HasPrefix(line, "go ") {
			gomod += line + "\n"
		}
		if f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require ")); len(f) >= 2 && strings.Contains(f[0], ".") && strings.HasPrefix(f[1], "v") {
			gomod += "require " + f[0] + " " + f[1] + "\n"
		}
	}
	sum, err := os.ReadFile(filepath.Join(repo, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"go.mod": []byte(gomod), "go.sum": sum, "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// And the layout methods' fields and the rewrites of 1.0's changes,
	// in packages of their own.
	for _, pkg := range []string{"layout", "rewrites"} {
		src, err := os.ReadFile("testdata/" + pkg + ".golden")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, pkg), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, pkg, pkg+".go"), src, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "vet", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the migrated counter does not build: %v\n%s", err, out)
	}
}

// TestDotImport leaves a file importing ui with a dot as it is, saying why.
func TestDotImport(t *testing.T) {
	src := []byte("package p\n\nimport . \"github.com/egoist/mygo/ui\"\n\nfunc v(c *Context) { Box(c) }\n")
	got, err := File("p.go", src)
	if err != nil {
		t.Fatal(err)
	}
	if got.Changed || len(got.Notes) != 1 {
		t.Fatalf("got %+v", got)
	}
}

// TestImports fixes the imports of files with more than one import
// declaration, and of files that used ui only for what moved to style.
func TestImports(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{
			"blocks",
			"package p\n\nimport \"fmt\"\n\nimport \"github.com/egoist/mygo/ui\"\n\nvar red = ui.Hex(\"#f00\")\n\nfunc v(c *ui.Context) { ui.Text(c, fmt.Sprintf(\"%d\", 1)) }\n",
			"package p\n\nimport (\n\ts \"github.com/egoist/mygo/style\"\n\t\"github.com/egoist/mygo/ui\"\n)\n\nvar red = s.Hex(\"#f00\")\n\nfunc v() { ui.Textf(\"%d\", 1) }\n",
		},
		{
			"style only",
			"package p\n\nimport \"github.com/egoist/mygo/ui\"\n\nvar red = ui.Hex(\"#f00\")\n",
			"package p\n\nimport s \"github.com/egoist/mygo/style\"\n\nvar red = s.Hex(\"#f00\")\n",
		},
		{
			"style only in a group",
			"package p\n\nimport (\n\t\"os\"\n\n\t\"github.com/egoist/mygo/ui\"\n)\n\nvar red = ui.Hex(\"#f00\")\nvar _ = os.Args\n",
			"package p\n\nimport (\n\t\"os\"\n\n\ts \"github.com/egoist/mygo/style\"\n)\n\nvar red = s.Hex(\"#f00\")\nvar _ = os.Args\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := File("p.go", []byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			if string(got.Source) != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got.Source, tc.want)
			}
		})
	}
}

// TestStylesElsewhere styles what an element takes as a style although
// another element has a method of that name: a TextInput's selection
// color and a SplitButton's gap, while a Split's Gap stays its own.
func TestStylesElsewhere(t *testing.T) {
	src := "package p\n\nimport \"github.com/egoist/mygo/ui\"\n\nvar red = ui.Hex(\"#f00\")\n\nfunc v(c *ui.Context, t *ui.Signal[string], n *ui.Signal[float32]) {\n" +
		"\tui.TextInput(c, t).SelectionColor(red)\n" +
		"\tui.SplitButton(c, \"Save\").Gap(4)\n" +
		"\tui.Split(c, n, func() {}, func() {}).Gap(4)\n}\n"
	got, err := File("p.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	out := string(got.Source)
	for _, want := range []string{"SelectionColor: red", "ui.SplitButton(\"Save\").Style(ui.Style{Gap: 4})", "func() {}).Gap(4)"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// TestChanges checks the TODOs left at what 1.0 changed under the same
// names (testdata/changes.input) and the rewrites of what it changed
// mechanically (testdata/rewrites.input, which TestCounterBuilds builds).
func TestChanges(t *testing.T) {
	src, err := os.ReadFile("testdata/changes.input")
	if err != nil {
		t.Fatal(err)
	}
	got, err := File("changes.go", src)
	if err != nil {
		t.Fatal(err)
	}
	out, notes := string(got.Source), strings.Join(got.Notes, "\n")
	for _, want := range []string{
		`ui.TextInput(nil).Placeholder("Name").Focus()`, // the input's methods first
		`ui.Box().AnimatePose(s.Pose{X: 4}, ui.Smooth)`, // no Fade
		`t.Tab().Children(`,
		`ui.TabsBase(nil)`,
		`ui.Box().ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})`,
		`p.Border(r, s.Hex("#000"), 1, 6)`,
		`page    ui.PageTransition`,
		`a.m = ui.Identity`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in:\n%s", want, out)
		}
	}
	for _, want := range []string{
		".Opacity(a.opacity) became a field of a ui.Style made once",
		"style.Pose has no Fade",
		"ui.List takes the items and a key in 1.0",
		"ui.Breadcrumbs takes a function in 1.0",
		"ui.Switch takes a label in 1.0",
		".Tab() takes no index in 1.0",
		"ui.AlertDialog returns nothing in 1.0",
		".Focus() gives the focus once",
		".Truncated() returns a ui.Reader[bool]",
		".InView takes ui.InViewOptions",
		"c.Size() returns a ui.Reader[ui.Size]",
		"c.WindowActive() returns a ui.Reader[bool]",
		"c.After(d, fn) runs fn then",
		"c.AnimationFrame is gone",
		"stripes are Style's Gradient",
		"ClipInset is a field of ui.Style",
		"ui.Transform is ui.Matrix in 1.0, whose zero value collapses the plane",
		"ui.Placement places popovers and menus in 1.0",
		"ui.Selector is a reactive selector in 1.0",
		"glass.NewGroup takes the group's settings",
	} {
		if !strings.Contains(notes, want) {
			t.Errorf("missing note %q in:\n%s", want, notes)
		}
	}
	for _, wrong := range []string{"s.ScrollBoth()", "Fade: 0.5", "is not in 1.0: see docs/ui/migration.md", "&s.Palette", "s.Center)"} {
		if strings.Contains(out, wrong) {
			t.Errorf("%s in:\n%s", wrong, out)
		}
	}
}
