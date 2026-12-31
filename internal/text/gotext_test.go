//go:build linux && !android

package text

import (
	"encoding/binary"
	"maps"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"golang.org/x/image/font/gofont/goregular"
)

// pureSystem returns a System drawing with the pure-Go engine, on any
// platform: UsePureEngine picks it on Linux only.
func pureSystem() *System {
	s := newSystem()
	s.eng = newGoText()
	return s
}

// withTables returns a copy of a TrueType font with tables added or replaced.
func withTables(data []byte, add map[string][]byte) []byte {
	n := int(binary.BigEndian.Uint16(data[4:]))
	tables := map[string][]byte{}
	for i := range n {
		r := data[12+16*i:]
		off, size := binary.BigEndian.Uint32(r[8:]), binary.BigEndian.Uint32(r[12:])
		tables[string(r[:4])] = data[off : off+size]
	}
	maps.Copy(tables, add)
	tags := make([]string, 0, len(tables))
	for tag := range tables {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	out := binary.BigEndian.AppendUint32(nil, binary.BigEndian.Uint32(data))
	out = binary.BigEndian.AppendUint16(out, uint16(len(tags)))
	out = append(out, 0, 0, 0, 0, 0, 0)
	off := 12 + 16*len(tags)
	for _, tag := range tags {
		out = append(out, tag...)
		out = binary.BigEndian.AppendUint32(out, 0)
		out = binary.BigEndian.AppendUint32(out, uint32(off))
		out = binary.BigEndian.AppendUint32(out, uint32(len(tables[tag])))
		off += (len(tables[tag]) + 3) &^ 3
	}
	for _, tag := range tags {
		out = append(out, tables[tag]...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	return out
}

// variableGo is Go Regular with a wght axis from 100 to 900 whose glyphs all
// advance by widen font units more at 900.
func variableGo(t *testing.T, widen int) []byte {
	face, err := font.ParseTTF(strings.NewReader(string(goregular.TTF)))
	if err != nil {
		t.Fatal(err)
	}
	ld, err := ot.NewLoader(strings.NewReader(string(goregular.TTF)))
	if err != nil {
		t.Fatal(err)
	}
	maxp, err := ld.RawTable(ot.MustNewTag("maxp"))
	if err != nil || face == nil {
		t.Fatal(err)
	}
	glyphs := int(binary.BigEndian.Uint16(maxp[4:]))
	u16 := func(b []byte, v ...int) []byte {
		for _, x := range v {
			b = binary.BigEndian.AppendUint16(b, uint16(x))
		}
		return b
	}
	u32 := func(b []byte, v ...int) []byte {
		for _, x := range v {
			b = binary.BigEndian.AppendUint32(b, uint32(x))
		}
		return b
	}
	fvar := u16(nil, 1, 0, 16, 2, 1, 20, 0, 8)
	fvar = append(fvar, "wght"...)
	fvar = u32(fvar, 100<<16, 400<<16, 900<<16)
	fvar = u16(fvar, 0, 256)
	// The item variation store: one region up to the axis's maximum, and a
	// delta a glyph.
	store := u16(nil, 1)
	store = u32(store, 12)
	store = u16(store, 1)
	store = u32(store, 22)
	store = u16(store, 1, 1, 0, 1<<14, 1<<14) // the region list
	store = u16(store, glyphs, 1, 1, 0)
	for range glyphs {
		store = u16(store, widen)
	}
	hvar := u16(nil, 1, 0)
	hvar = u32(hvar, 20, 0, 0, 0)
	hvar = append(hvar, store...)
	return withTables(goregular.TTF, map[string][]byte{"fvar": fvar, "HVAR": hvar})
}

// iconFont is Go Regular whose only character is r, drawn as A.
func iconFont(t *testing.T, r rune) []byte {
	face, err := font.ParseTTF(strings.NewReader(string(goregular.TTF)))
	if err != nil {
		t.Fatal(err)
	}
	gid, ok := face.NominalGlyph('A')
	if !ok {
		t.Fatal("no A")
	}
	b := []byte{0, 0, 0, 1, 0, 3, 0, 10, 0, 0, 0, 12} // one format 12 subtable
	b = append(b, 0, 12, 0, 0)
	b = binary.BigEndian.AppendUint32(b, 28) // length
	b = binary.BigEndian.AppendUint32(b, 0)  // language
	b = binary.BigEndian.AppendUint32(b, 1)  // groups
	b = binary.BigEndian.AppendUint32(b, uint32(r))
	b = binary.BigEndian.AppendUint32(b, uint32(r))
	b = binary.BigEndian.AppendUint32(b, uint32(gid))
	return withTables(goregular.TTF, map[string][]byte{"cmap": b})
}

func inkOf(s *System, img GlyphImage) (n int) {
	for y := range int(img.H) {
		for x := range int(img.W) {
			n += int(s.MaskAtlas.Pix[(int(img.Y)+y)*s.MaskAtlas.W+int(img.X)+x])
		}
	}
	return n
}

// Shapers of go-text cache by *font.Font, so the weights of a variable font
// must not share one, in whichever order they are first used.
func TestGoTextVariableFontAdvances(t *testing.T) {
	data := variableGo(t, 500)
	for _, weights := range [][]int{{400, 900, 650}, {900, 650, 400}} {
		s := pureSystem()
		if err := s.RegisterFont(data, "MyGo Var"); err != nil {
			t.Fatal(err)
		}
		width := map[int]float32{}
		for _, w := range weights {
			width[w] = s.Layout(Params{Text: "mmmm", Style: Style{Family: "MyGo Var", Size: 20.48, Weight: w}}).Width
		}
		// Go has 2048 units an em, so 500 units are 5 DIPs at 20.48.
		if d := width[900] - width[400]; math.Abs(float64(d-4*5)) > 0.2 {
			t.Errorf("%v: bold is %v wider than regular, not 20", weights, d)
		}
		if d := width[650] - width[400]; math.Abs(float64(d-4*2.5)) > 0.2 {
			t.Errorf("%v: semibold is %v wider than regular, not 10", weights, d)
		}
		// A variable font draws its weights itself, without emboldening.
		g := s.Layout(Params{Text: "l", Style: Style{Family: "MyGo Var", Size: 32, Weight: 900}}).Lines[0].Glyphs[0]
		r := s.Layout(Params{Text: "l", Style: Style{Family: "MyGo Var", Size: 32}}).Lines[0].Glyphs[0]
		if a, b := inkOf(s, s.Glyph(g.Font, g.ID, 1, 0, 0, false, false)), inkOf(s, s.Glyph(r.Font, r.ID, 1, 0, 0, false, false)); a != b {
			t.Errorf("a font without outline variations is drawn with ink %d bold, %d regular", a, b)
		}
	}
}

// Shapers of go-text round sizes up to whole numbers.
func TestGoTextFractionalSize(t *testing.T) {
	s := pureSystem()
	if err := s.RegisterFont(goregular.TTF, "MyGo Go"); err != nil {
		t.Fatal(err)
	}
	width := func(size float32) float32 {
		return s.Layout(Params{Text: "Handgloves and sheep", Style: Style{Family: "MyGo Go", Size: size}}).Width
	}
	base := width(100)
	for _, size := range []float32{13, 13.25, 13.5, 13.75, 14} {
		if got, want := width(size), base*size/100; math.Abs(float64(got-want)) > 0.3 {
			t.Errorf("%v DIPs: %v wide, want %v", size, got, want)
		}
	}
}

func TestGoTextDeferredRegisterFont(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux chooses its engine")
	}
	s := newSystem()
	if err := s.RegisterFont([]byte("not a font"), "Broken"); err == nil {
		t.Error("registered a broken font")
	}
	if err := s.RegisterFont(goregular.TTF, "MyGo Deferred"); err != nil {
		t.Fatal(err)
	}
	if s.eng != nil {
		t.Fatal("registering a font started the engine")
	}
	s.UsePureEngine()
	l := s.Layout(Params{Text: "Hi", Style: Style{Family: "MyGo Deferred"}})
	if _, ok := s.eng.(*gotextEngine); !ok {
		t.Fatalf("engine %T", s.eng)
	}
	e := s.eng.(*gotextEngine)
	if len(e.registered) != 1 || s.pendingFonts != nil {
		t.Fatalf("%d fonts registered, %d pending", len(e.registered), len(s.pendingFonts))
	}
	if f := l.Lines[0].Glyphs[0].Font; !f.data.(*gtFace).src.app {
		t.Error("text does not use the deferred font")
	}
}

// Icon fonts draw their private use characters whatever the family of the
// text.
func TestGoTextPUAIconFont(t *testing.T) {
	const icon = 0x10FF00 // no system font has plane 16's private use
	s := pureSystem()
	if err := s.RegisterFont(iconFont(t, icon), "MyGo Icons"); err != nil {
		t.Fatal(err)
	}
	for _, family := range []string{"", "monospace", "MyGo Icons"} {
		l := s.Layout(Params{Text: "a" + string(rune(icon)), Style: Style{Family: family, Size: 20}})
		var g Glyph
		for _, gl := range l.Lines[0].Glyphs {
			if gl.Cluster == 1 {
				g = gl
			}
		}
		if g.Font == nil || g.ID == 0 {
			t.Fatalf("family %q: the icon has no glyph: %+v", family, g)
		}
		if img := s.Glyph(g.Font, g.ID, 1, 0, 0, false, false); !img.OK || inkOf(s, img) == 0 {
			t.Errorf("family %q: the icon draws nothing", family)
		}
	}
}

// A read-only root file system leaves no directory for the index of system
// fonts: text is drawn with the app's fonts and the embedded one.
func TestGoTextReadOnlyCache(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// Directories below a file cannot be made, even by root.
	for _, env := range []string{"HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP", "LocalAppData"} {
		t.Setenv(env, filepath.Join(file, "no"))
	}
	if dir := fontCacheDir(); dir != "" {
		t.Skipf("%s is writable", dir)
	}
	s := pureSystem()
	l := s.Layout(Params{Text: "Hello, 世界", Style: Style{Size: 16}})
	if len(l.Lines) != 1 || len(l.Lines[0].Glyphs) != 9 || l.Width < 30 {
		t.Fatalf("%d lines, %v wide", len(l.Lines), l.Width)
	}
	g := l.Lines[0].Glyphs[0]
	if img := s.Glyph(g.Font, g.ID, 1, 0, 0, false, false); !img.OK {
		t.Error("the embedded font draws nothing")
	}
}

func TestGoTextWrap(t *testing.T) {
	s := pureSystem()
	if err := s.RegisterFont(goregular.TTF, "MyGo Go"); err != nil {
		t.Fatal(err)
	}
	style := Style{Family: "MyGo Go", Size: 14}
	for _, value := range []string{"11", "1911", "2011-04-17", "11:30", "AV", "office", "two words", "trailing "} {
		for _, keep := range []bool{false, true} {
			p := Params{Text: value, Style: style, KeepSpaces: keep}
			p.Width = s.Layout(p).Width
			for _, maxLines := range []int{0, 1} {
				p.MaxLines = maxLines
				if l := s.Layout(p); len(l.Lines) != 1 || l.Truncated || l.Lines[0].End != len(l.Runes) {
					t.Errorf("%q at its width %g, MaxLines %d: %d lines, truncated %v", value, p.Width, maxLines, len(l.Lines), l.Truncated)
				}
			}
		}
	}
	// A line separator or bare CR / paragraph separator breaks without panicking.
	for _, sample := range []string{"a\u2028b", "a\rb", "a\u2029b", "a\u0085b"} {
		if l := s.Layout(Params{Text: sample, Style: style}); len(l.Lines) != 2 || l.Lines[1].Start != 2 {
			t.Errorf("%q made %d lines", sample, len(l.Lines))
		}
	}
	// A word longer than the line breaks between graphemes.
	l := s.Layout(Params{Text: "abcdefghij", Style: style, Width: 30})
	if len(l.Lines) < 2 {
		t.Fatalf("%d lines", len(l.Lines))
	}
	for i, line := range l.Lines {
		if line.Width > 30.1 || i > 0 && line.Start != l.Lines[i-1].End {
			t.Errorf("line %d: %d-%d, %v wide", i, line.Start, line.End, line.Width)
		}
	}
	// Tabs go to stops eight spaces apart.
	space := s.Layout(Params{Text: " ", Style: style, KeepSpaces: true}).Width
	a := s.Layout(Params{Text: "a\tx", Style: style}).Lines[0].Glyphs[2].X
	b := s.Layout(Params{Text: "abc\tx", Style: style}).Lines[0].Glyphs[4].X
	if math.Abs(float64(a-8*space)) > 0.1 || math.Abs(float64(b-a)) > 0.1 {
		t.Errorf("tab stops at %v and %v, a space is %v", a, b, space)
	}
}

func TestGoTextBidiAndCarets(t *testing.T) {
	s := pureSystem()
	l := s.Layout(Params{Text: "abc אבג def", Style: Style{Size: 18}})
	line := l.Lines[0]
	// Glyphs are in visual order, the Hebrew reversed.
	var clusters []int
	for i, g := range line.Glyphs {
		clusters = append(clusters, g.Cluster)
		if i > 0 && g.X < line.Glyphs[i-1].X {
			t.Errorf("glyph %d is left of the one before", i)
		}
		if g.RTL != (g.Cluster >= 4 && g.Cluster < 7) {
			t.Errorf("rune %d is RTL %v", g.Cluster, g.RTL)
		}
	}
	if want := []int{0, 1, 2, 3, 6, 5, 4, 7, 8, 9, 10}; !slices.Equal(clusters, want) {
		t.Errorf("visual order %v, want %v", clusters, want)
	}
	up, _, _ := l.CaretAt(CaretPosition{4, Upstream})
	down, _, _ := l.CaretAt(CaretPosition{4, Downstream})
	if up >= down {
		t.Errorf("bidi caret edges %v and %v", up, down)
	}
	// A right-to-left paragraph wraps in logical order, each line in visual.
	rtl := s.Layout(Params{Text: "שלום abc def עולם", Style: Style{Size: 18}, Width: 70})
	if len(rtl.Lines) < 2 || !rtl.Lines[0].RTL || rtl.Lines[0].Start != 0 {
		t.Fatalf("%d lines", len(rtl.Lines))
	}
	for i, line := range rtl.Lines {
		if i > 0 && line.Start != rtl.Lines[i-1].End {
			t.Errorf("line %d starts at %d", i, line.Start)
		}
	}
}

func TestGoTextMarksAndClusters(t *testing.T) {
	s := pureSystem()
	text := "e\u0301 office"
	l := s.Layout(Params{Text: text, Style: Style{Size: 20}})
	n := 0
	seen := map[int]bool{}
	for _, g := range l.Lines[0].Glyphs {
		if !seen[g.Cluster] {
			seen[g.Cluster] = true
			n += g.Runes
		}
	}
	if n != len([]rune(text)) {
		t.Errorf("clusters hold %d runes of %d", n, len([]rune(text)))
	}
	// Letter spacing is added once per cluster.
	spaced := s.Layout(Params{Text: text, Style: Style{Size: 20, LetterSpacing: 10}})
	if d, want := spaced.Width-l.Width, float32(10*len(seen)); math.Abs(float64(d-want)) > 0.5 {
		t.Errorf("spacing widens by %v, want %v", d, want)
	}
}

func TestGoTextDecorations(t *testing.T) {
	s := pureSystem()
	l := s.Layout(Params{Text: "Hello world", Style: Style{Size: 7}})
	for _, d := range []Decoration{Underline, Strikethrough} {
		for _, scale := range []float32{1, 1.25, 2} {
			strokes := s.Decorate(l, 0, 0, len(l.Lines[0].Glyphs), 3, 0.3, scale, d, LineStyle{})
			if len(strokes) != 1 {
				t.Fatalf("%d strokes", len(strokes))
			}
			st := strokes[0]
			if h := st.Bottom - st.Top; h < 1 || h != float32(int(h)) || st.Top != float32(math.Floor(float64(st.Top))) {
				t.Errorf("decoration %d at %v: %+v", d, scale, st)
			}
		}
	}
}

func TestGoTextGlyphRaster(t *testing.T) {
	s := pureSystem()
	if err := s.RegisterFont(goregular.TTF, "MyGo Go"); err != nil {
		t.Fatal(err)
	}
	l := s.Layout(Params{Text: "l", Style: Style{Family: "MyGo Go", Size: 16}})
	g := l.Lines[0].Glyphs[0]
	at := func(x float32) GlyphImage { return s.Glyph(g.Font, g.ID, 2, x, 0, false, false) }
	plain := at(10)
	if !plain.OK || plain.Colored || plain.Top >= 0 || inkOf(s, plain) == 0 {
		t.Fatalf("%+v", plain)
	}
	// Four positions a pixel, rounded to the nearest quarter, each drawn once.
	if at(10.12) != at(10) || at(10.13) == at(10) || at(10.38) == at(10.13) {
		t.Error("not four positions a pixel")
	}
	if s.JoinsGlyphs() {
		t.Error("glyphs are joined")
	}
	// A family with one face is made bold and italic.
	draw := func(weight int, italic bool) GlyphImage {
		l := s.Layout(Params{Text: "|", Style: Style{Family: "MyGo Go", Size: 16, Weight: weight, Italic: italic}})
		g := l.Lines[0].Glyphs[0]
		return s.Glyph(g.Font, g.ID, 2, 10, 0, false, false)
	}
	plain, bold, italic := draw(400, false), draw(700, false), draw(400, true)
	if inkOf(s, bold) <= inkOf(s, plain) || bold.W <= plain.W {
		t.Errorf("bold %d×%d with ink %d, plain %d×%d with %d", bold.W, bold.H, inkOf(s, bold), plain.W, plain.H, inkOf(s, plain))
	}
	if italic.W <= plain.W+2 {
		t.Errorf("italic is %d wide, plain %d", italic.W, plain.W)
	}
}

func TestGoTextColorEmoji(t *testing.T) {
	s := pureSystem()
	l := s.Layout(Params{Text: "🎉", Style: Style{Size: 32}})
	g := l.Lines[0].Glyphs[0]
	img := s.Glyph(g.Font, g.ID, 1, 0, 0, false, false)
	if !img.OK || !img.Colored {
		t.Skipf("no color emoji font MyGo draws: %+v", img)
	}
	if img.W < 24 || img.W > 48 || img.Top > -20 {
		t.Errorf("%+v", img)
	}
}

func TestValidTempCacheDir(t *testing.T) {
	base := t.TempDir()
	good := filepath.Join(base, "good")
	if err := os.Mkdir(good, 0o700); err != nil {
		t.Fatal(err)
	}
	if !validTempCacheDir(good) {
		t.Error("valid 0700 directory rejected")
	}

	link := filepath.Join(base, "link")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	if validTempCacheDir(link) {
		t.Error("symlink accepted as temp cache directory")
	}

	wide := filepath.Join(base, "wide")
	if err := os.Mkdir(wide, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(wide, 0o777); err != nil {
		t.Fatal(err)
	}
	if validTempCacheDir(wide) {
		t.Error("world-writable directory accepted as temp cache directory")
	}
}

func BenchmarkGoTextLayout(b *testing.B) {
	s := pureSystem()
	p := Params{Text: "The quick brown fox jumps over the lazy dog, and then some more words follow to wrap the paragraph over a few lines.", Style: Style{Size: 14}, Width: 300}
	s.Layout(p)
	b.ReportAllocs()
	for b.Loop() {
		s.mu.Lock()
		s.layout(p)
		s.mu.Unlock()
	}
}

func BenchmarkGoTextGlyph(b *testing.B) {
	s := pureSystem()
	if err := s.RegisterFont(goregular.TTF, "MyGo Go"); err != nil {
		b.Fatal(err)
	}
	l := s.Layout(Params{Text: "The quick brown fox jumps over 0123456789!", Style: Style{Family: "MyGo Go", Size: 20}})
	e := s.eng.(*gotextEngine)
	glyphs := l.Lines[0].Glyphs
	b.ReportAllocs()
	for b.Loop() {
		for _, g := range glyphs {
			_ = e.glyph(g.Font, g.ID, 2, 0, 0, false)
		}
	}
}
