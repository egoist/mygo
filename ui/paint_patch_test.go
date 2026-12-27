package ui

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/egoist/mygo/internal/gpu"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/style"
)

// sceneChecksum computes a deterministic semantic FNV-1a checksum over s,
// resolving all indexed sub-tables (Glyphs, Stops, Images, Wide, Effects,
// GlyphTransforms) so scenes that draw identical content produce identical
// checksums regardless of unused backing-table slack.
func sceneChecksum(s *scene.Scene) uint64 {
	h := fnv.New64a()
	var buf [8]byte
	u32 := func(v uint32) {
		binary.LittleEndian.PutUint32(buf[:4], v)
		h.Write(buf[:4])
	}
	u64 := func(v uint64) {
		binary.LittleEndian.PutUint64(buf[:8], v)
		h.Write(buf[:8])
	}
	f32 := func(v float32) {
		if v == 0 {
			v = 0 // canonicalize -0
		}
		u32(math.Float32bits(v))
	}
	col := func(c scene.Color) {
		buf[0], buf[1], buf[2], buf[3] = c.R, c.G, c.B, c.A
		h.Write(buf[:4])
	}
	rect := func(r scene.Rect) { f32(r.X); f32(r.Y); f32(r.W); f32(r.H) }
	affine := func(a scene.Affine) {
		if !a.Set {
			u32(0)
			return
		}
		u32(1)
		f32(a.A)
		f32(a.B)
		f32(a.C)
		f32(a.D)
		f32(a.X)
		f32(a.Y)
		f32(a.G)
		f32(a.H)
		if a.Behind {
			u32(1)
		} else {
			u32(0)
		}
	}
	wide := func(w uint16) {
		if w == 0 {
			u32(0)
			return
		}
		u32(1)
		wc := s.Wide[w-1]
		u32(uint32(wc.Set))
		for _, v := range wc.Color {
			f32(v)
		}
		for _, v := range wc.Color2 {
			f32(v)
		}
		for _, v := range wc.Border {
			f32(v)
		}
	}
	hashGlyphs := func(lo, hi int32) {
		u32(uint32(hi - lo))
		for i := lo; i < hi; i++ {
			g := &s.Glyphs[i]
			f32(g.X)
			f32(g.Y)
			f32(g.W)
			f32(g.H)
			u32(uint32(g.U)<<16 | uint32(g.V))
			u32(uint32(g.UW)<<16 | uint32(g.VH))
			col(g.Color)
			var flags uint32
			if g.Colored {
				flags |= 1
			}
			if g.Subpixel {
				flags |= 2
			}
			if g.Thin {
				flags |= 4
			}
			if g.Shape {
				flags |= 8
			}
			u32(flags)
			wide(g.Wide)
			affine(s.GlyphTransform(g))
		}
	}

	u32(uint32(s.Width))
	u32(uint32(s.Height))
	f32(s.Scale)
	col(s.Background)
	col(s.Clear)
	u32(uint32(len(s.Ops)))
	for i := range s.Ops {
		op := &s.Ops[i]
		u32(uint32(op.Kind))
		rect(op.Rect)
		for _, r := range op.Radii {
			f32(r)
		}
		col(op.Color)
		col(op.Color2)
		col(op.BorderColor)
		for _, b := range op.Border {
			f32(b)
		}
		u32(uint32(op.Paint))
		for _, gv := range op.Gradient {
			f32(gv)
		}
		f32(op.Blur)
		f32(op.Opacity)
		rect(op.Cast)
		for _, r := range op.CastRadii {
			f32(r)
		}
		rect(op.Src)
		var flags uint32
		if op.Continuous {
			flags |= 1
		}
		if op.Inset {
			flags |= 2
		}
		if op.Dashed {
			flags |= 4
		}
		if op.BorderPaint {
			flags |= 8
		}
		u32(flags)
		affine(op.Transform)
		wide(op.Wide)
		if img := s.ImageOf(op); img != nil {
			u64(img.ID())
			u64(img.Version())
		} else {
			u64(0)
		}
		if op.Stops[1] > op.Stops[0] {
			u32(uint32(op.Stops[1] - op.Stops[0]))
			for si := op.Stops[0]; si < op.Stops[1]; si++ {
				st := s.Stops[si]
				col(st.Color)
				f32(st.At)
			}
		} else {
			u32(0)
		}
		switch op.Kind {
		case scene.OpGlyphs:
			hashGlyphs(op.Start, op.End)
		case scene.OpEffect:
			fx := &s.Effects[op.Start]
			f32(fx.Blur)
			hashGlyphs(fx.Glyphs[0], fx.Glyphs[1])
		}
	}
	return h.Sum64()
}

func makeTestBitmap(w, h int, c color.RGBA) *Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	return NewBitmap(img)
}

// TestTryPatchPaintMultiLeaf verifies multi-leaf incremental patching (up to 64
// dirty leaves, including 41-leaf table updates with mixed dGl == 0 and
// dGl != 0, mixed visible + offscreen leaves, and >64 overflow fallback), plus
// end-to-end 64-op scene.Differ + gpu.Builder.tryPatch replay.
func TestTryPatchPaintMultiLeaf(t *testing.T) {
	const nRows = 40
	type rowSigs struct {
		price, chg, pct, vol *Signal[string]
		up                   *Signal[bool]
	}
	build := func() (func(), *Signal[string], []rowSigs) {
		title := NewSignal("Streaming quotes · tick 0")
		rs := make([]rowSigs, nRows)
		for i := range nRows {
			rs[i] = rowSigs{
				price: NewSignal(fmt.Sprintf("%.2f", 100.0+float64(i))),
				chg:   NewSignal("+1.25"),
				pct:   NewSignal("+1.2%"),
				vol:   NewSignal(fmt.Sprintf("%d", 1000+i)),
				up:    NewSignal(i%2 == 0),
			}
		}
		upC := style.Hex("#1a7f37")
		dnC := style.Hex("#cf222e")
		view := func() {
			Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Hex("#ffffff")), style.Padding(8), style.Gap(1)).Children(func() {
				Text(title).Style(style.FontSize(14))
				Column().Style(style.Gap(1)).Children(func() {
					for i := range nRows {
						r := rs[i]
						Row().Style(style.Height(18), style.Gap(8)).Children(func() {
							Text(fmt.Sprintf("SYM%02d", i)).Style(style.Width(60), style.FontSize(12))
							Text(r.price).Style(style.Width(80), style.FontSize(12))
							Text(r.chg).Style(style.Width(70), style.FontSize(12), style.TextColor(func() style.Color {
								if r.up.Get() {
									return upC
								}
								return dnC
							}))
							Text(r.pct).Style(style.Width(70), style.FontSize(12), style.TextColor(func() style.Color {
								if r.up.Get() {
									return upC
								}
								return dnC
							}))
							Text(r.vol).Style(style.Width(80), style.FontSize(12))
						})
					}
				})
			})
		}
		return view, title, rs
	}

	vPatch, titleP, rsP := build()
	vWhole, titleW, rsW := build()
	tPatch := NewTester(vPatch, 460, 820)
	tWhole := NewTester(vWhole, 460, 820)
	tWhole.e.checkScene = true // force full paint on reference Tester
	tPatch.Frame()
	tWhole.Frame()

	var diff scene.Differ
	var gb gpu.Builder
	gb.Differ = &diff
	diff.Diff(tPatch.scene())
	gb.Build(tPatch.scene(), nil)
	diff.Remember(tPatch.scene())

	// Step 1: 41 dirty leaves (1 title + 10 rows * 4 cells), dGl == 0 and dGl != 0.
	for step := range 6 {
		apply := func(title *Signal[string], rs []rowSigs) {
			title.Set(fmt.Sprintf("Streaming quotes · tick %d", step+1))
			for j := range 10 {
				idx := (step*7 + j*3) % nRows
				if step%2 == 0 {
					rs[idx].price.Set(fmt.Sprintf("%.2f", 100.12+float64(step+j)))
					rs[idx].chg.Set(fmt.Sprintf("%+.2f", float64(step-2)*0.33))
					rs[idx].pct.Set(fmt.Sprintf("%+.1f%%", float64(step-2)*0.4))
					rs[idx].vol.Set(fmt.Sprintf("%d", 1000+step*17+j))
				} else {
					// Change glyph lengths wildly (growing and shrinking).
					rs[idx].price.Set(fmt.Sprintf("%.2f", 9.5+float64(j)*1000))
					rs[idx].chg.Set("+0.1")
					rs[idx].pct.Set("+12.34%")
					rs[idx].vol.Set(fmt.Sprintf("%d", 9+j*12345))
				}
				rs[idx].up.Set((step+j)%2 == 0)
			}
		}
		apply(titleP, rsP)
		apply(titleW, rsW)

		before := tPatch.Stats().Painted
		tPatch.Frame()
		painted := tPatch.Stats().Painted - before
		tWhole.Frame()

		sp, sw := tPatch.scene(), tWhole.scene()
		if bad := sceneMisfit(sp); bad != "" {
			t.Fatalf("step %d misfit: %s", step, bad)
		}
		if painted > 45 {
			t.Fatalf("step %d painted %d nodes (expected multi-leaf tryPatchPaint <= 45)", step, painted)
		}
		if got, want := sceneChecksum(sp), sceneChecksum(sw); got != want {
			t.Fatalf("step %d sceneChecksum mismatch: got %x want %x", step, got, want)
		}
		if !bytes.Equal(tPatch.Image().Pix, tWhole.Image().Pix) {
			t.Fatalf("step %d pixels differed from whole render", step)
		}

		// Verify 41 changed ops stay on O(K) Differ + gpu.Builder.tryPatch!
		diff.Diff(sp)
		changed, ok := diff.SameOrderChanged()
		if !ok || len(changed) > 64 {
			t.Fatalf("step %d SameOrderChanged failed: ok=%v len=%d", step, ok, len(changed))
		}
		gb.Build(sp, nil)
		diff.Remember(sp)
	}

	// Step 2: >64 dirty leaves (overflow) cleanly falls back to full paint.
	for i := range 20 {
		rsP[i].price.Set("1.00")
		rsP[i].chg.Set("0.00")
		rsP[i].pct.Set("0.0%")
		rsP[i].vol.Set("1")
		rsW[i].price.Set("1.00")
		rsW[i].chg.Set("0.00")
		rsW[i].pct.Set("0.0%")
		rsW[i].vol.Set("1")
	}
	tPatch.Frame()
	tWhole.Frame()
	if bad := sceneMisfit(tPatch.scene()); bad != "" {
		t.Fatalf("overflow misfit: %s", bad)
	}
	if sceneChecksum(tPatch.scene()) != sceneChecksum(tWhole.scene()) || !bytes.Equal(tPatch.Image().Pix, tWhole.Image().Pix) {
		t.Fatal("overflow frame differed from whole render")
	}
}

// TestTryPatchPaintLocalizedGuards verifies that unrelated Images, Gradients
// (Stops), Themed subtrees, ZIndex siblings, and open Popover layers do not
// disable tryPatchPaint — and that patching leaves inside Themed and inside/
// before Popover layers (including dGl != 0 shifting layer glA) matches a full
// render bit-for-bit.
func TestTryPatchPaintLocalizedGuards(t *testing.T) {
	avatar := makeTestBitmap(24, 24, color.RGBA{40, 120, 220, 255})
	build := func() (func(), *Signal[string], *Signal[string], *Signal[string]) {
		mainTxt := NewSignal("Main 0")
		themedTxt := NewSignal("Dark 0")
		popTxt := NewSignal("Pop 0")
		open := NewSignal(true)
		view := func() {
			Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Hex("#ffffff")), style.Padding(12), style.Gap(8)).Children(func() {
				// Unrelated Image + LinearGradient + ZIndex row.
				Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					Image(avatar).Style(style.Width(24), style.Height(24))
					Box().Style(style.Width(80), style.Height(24), GradientFill(LinearGradient{
						Angle: 90,
						Stops: []GradientStop{
							{Color: style.Hex("#2563eb"), At: 0},
							{Color: style.Hex("#7c3aed"), At: 1},
						},
					}))
					Box().Style(style.Width(20), style.Height(20), style.Background(style.Hex("#ef4444")), style.ZIndex(2))
					Box().Style(style.Width(20), style.Height(20), style.Background(style.Hex("#22c55e")), style.ZIndex(1))
				})
				Text(mainTxt).Style(style.Width(200), style.FontSize(14))
				Themed(DarkTheme()).Style(style.Padding(8), style.Gap(4)).Children(func() {
					Text(themedTxt).Style(style.Width(200), style.FontSize(14))
				})
				anchor := Box().Style(style.Width(60), style.Height(20), style.Background(style.Hex("#e5e7eb")))
				Popover(anchor, open, func(_ Element) {
					Column().Style(style.Padding(8), style.Background(style.Hex("#fef3c7"))).Children(func() {
						Text(popTxt).Style(style.Width(160), style.FontSize(13))
					})
				})
			})
		}
		return view, mainTxt, themedTxt, popTxt
	}

	vP, mP, thP, pP := build()
	vW, mW, thW, pW := build()
	tP := NewTester(vP, 400, 320)
	tW := NewTester(vW, 400, 320)
	tW.e.checkScene = true
	tP.Frame()
	tW.Frame()

	steps := []struct {
		name        string
		wantPainted int
		run         func(m, th, p *Signal[string])
	}{
		{"main_leaf_dGl_grow", 1, func(m, _, _ *Signal[string]) { m.Set("Main longer text 12345") }},
		{"themed_leaf_dGl_shrink", 1, func(_, th, _ *Signal[string]) { th.Set("D") }},
		{"popover_leaf_dGl_grow", 1, func(_, _, p *Signal[string]) { p.Set("Popover updated 987654") }},
		{"all_three_together", 3, func(m, th, p *Signal[string]) {
			m.Set("M")
			th.Set("Dark side updated!")
			p.Set("P2")
		}},
	}
	for _, st := range steps {
		st.run(mP, thP, pP)
		st.run(mW, thW, pW)
		before := tP.Stats().Painted
		tP.Frame()
		gotPainted := tP.Stats().Painted - before
		tW.Frame()

		if bad := sceneMisfit(tP.scene()); bad != "" {
			t.Fatalf("%s misfit: %s", st.name, bad)
		}
		if gotPainted != st.wantPainted {
			t.Fatalf("%s painted %d nodes, want %d (tryPatchPaint did not engage)", st.name, gotPainted, st.wantPainted)
		}
		if got, want := sceneChecksum(tP.scene()), sceneChecksum(tW.scene()); got != want {
			t.Fatalf("%s sceneChecksum mismatch: got %x want %x", st.name, got, want)
		}
		if !bytes.Equal(tP.Image().Pix, tW.Image().Pix) {
			t.Fatalf("%s pixels differed from whole render", st.name)
		}
	}
}

// TestTryPatchPaintContainerBgAndTextColor verifies container background-only
// patching (hovering Buttons) and pure TextColor recoloring without shaping.
func TestTryPatchPaintContainerBgAndTextColor(t *testing.T) {
	build := func() (func(), *Signal[style.Color], *Signal[string], *Signal[style.Color]) {
		txtCol := NewSignal(style.Hex("#111111"))
		txtStr := NewSignal("Hello World")
		rowBg := NewSignal(style.Hex("#ffffff"))
		view := func() {
			Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Hex("#ffffff")), style.Padding(12), style.Gap(8)).Children(func() {
				Row().Style(style.Gap(8)).Children(func() {
					Button("Alpha")
					Button("Beta")
					Button("Gamma")
				})
				Row().Style(style.Padding(6), style.Background(rowBg)).Children(func() {
					Text("Static child inside dynamic bg row")
				})
				Text(txtStr).Style(style.FontSize(14), style.TextColor(txtCol))
			})
		}
		return view, txtCol, txtStr, rowBg
	}

	vP, cP, sP, bgP := build()
	vW, cW, sW, bgW := build()
	tP := NewTester(vP, 400, 220)
	tW := NewTester(vW, 400, 220)
	tW.e.checkScene = true
	tP.Frame()
	tW.Frame()

	// 1. Hover Alpha -> Beta: exactly 2 Button container bg patches.
	aBox, _ := tP.Find("Alpha")
	bBox, _ := tP.Find("Beta")
	tP.MoveTo(Point{aBox.X + aBox.W/2, aBox.Y + aBox.H/2})
	tW.MoveTo(Point{aBox.X + aBox.W/2, aBox.Y + aBox.H/2})

	before := tP.Stats().Painted
	tP.MoveTo(Point{bBox.X + bBox.W/2, bBox.Y + bBox.H/2})
	gotPainted := tP.Stats().Painted - before
	tW.MoveTo(Point{bBox.X + bBox.W/2, bBox.Y + bBox.H/2})
	if gotPainted != 2 {
		t.Fatalf("button hover switch painted %d nodes, want 2", gotPainted)
	}
	if sceneChecksum(tP.scene()) != sceneChecksum(tW.scene()) || !bytes.Equal(tP.Image().Pix, tW.Image().Pix) {
		t.Fatal("button hover switch differed from whole render")
	}

	// 2. Pure TextColor change: 1 painted, 0 shaped, matches whole render.
	cP.Set(style.Hex("#dc2626"))
	cW.Set(style.Hex("#dc2626"))
	beforeP, beforeS := tP.Stats().Painted, tP.Stats().Shaped
	tP.Frame()
	tW.Frame()
	if dp, ds := tP.Stats().Painted-beforeP, tP.Stats().Shaped-beforeS; dp != 1 || ds != 0 {
		t.Fatalf("pure TextColor change: painted=%d shaped=%d, want 1 and 0", dp, ds)
	}
	if sceneChecksum(tP.scene()) != sceneChecksum(tW.scene()) || !bytes.Equal(tP.Image().Pix, tW.Image().Pix) {
		t.Fatal("pure TextColor change differed from whole render")
	}

	// 3. Simultaneous Text + TextColor change must update glyphs, not falsely reuse.
	sP.Set("Updated!")
	cP.Set(style.Hex("#16a34a"))
	sW.Set("Updated!")
	cW.Set(style.Hex("#16a34a"))
	tP.Frame()
	tW.Frame()
	if sceneChecksum(tP.scene()) != sceneChecksum(tW.scene()) || !bytes.Equal(tP.Image().Pix, tW.Image().Pix) {
		t.Fatal("simultaneous Text+TextColor change differed from whole render")
	}

	// 4. Container bg opaque -> transparent must safely fall back and match whole render.
	bgP.Set(style.Transparent)
	bgW.Set(style.Transparent)
	tP.Frame()
	tW.Frame()
	if sceneChecksum(tP.scene()) != sceneChecksum(tW.scene()) || !bytes.Equal(tP.Image().Pix, tW.Image().Pix) {
		t.Fatal("opaque->transparent container bg differed from whole render")
	}
}

// TestTryPatchPaintDifferentialFuzz runs a deterministic seeded sequence of
// randomized UI mutations (multi-leaf text/length/color changes, hover switches,
// Themed & Popover edits, offscreen ScrollView edits, opaque/alpha toggles, and
// scrolling) comparing incremental tryPatchPaint against full repaint frame by
// frame via sceneChecksum and pixel equality.
func TestTryPatchPaintDifferentialFuzz(t *testing.T) {
	avatar := makeTestBitmap(20, 20, color.RGBA{16, 185, 129, 255})
	const nCells = 16
	const nScroll = 40

	type fuzzModel struct {
		cells   [nCells]*Signal[string]
		colors  [nCells]*Signal[style.Color]
		scrolls [nScroll]*Signal[string]
		darkTxt *Signal[string]
		popTxt  *Signal[string]
		boxBg   *Signal[style.Color]
	}
	palette := []style.Color{
		style.Hex("#111827"),
		style.Hex("#dc2626"),
		style.Hex("#16a34a"),
		style.Hex("#2563eb"),
		style.Hex("#9333ea"),
	}
	words := []string{"0", "12.34", "999,999", "+0.05%", "-14.82%", "A", "Hello World!", "42", "3.1415926"}

	makeApp := func() (func(), *fuzzModel) {
		m := &fuzzModel{
			darkTxt: NewSignal("Dark 0"),
			popTxt:  NewSignal("Pop 0"),
			boxBg:   NewSignal(style.Hex("#f3f4f6")),
		}
		for i := range nCells {
			m.cells[i] = NewSignal(fmt.Sprintf("C%d", i))
			m.colors[i] = NewSignal(palette[i%len(palette)])
		}
		for i := range nScroll {
			m.scrolls[i] = NewSignal(fmt.Sprintf("Item %d", i))
		}
		open := NewSignal(true)
		view := func() {
			Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Hex("#ffffff")), style.Padding(8), style.Gap(6)).Children(func() {
				Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					Image(avatar).Style(style.Width(20), style.Height(20))
					Box().Style(style.Width(50), style.Height(20), GradientFill(LinearGradient{
						Angle: 45,
						Stops: []GradientStop{{Color: style.Hex("#0ea5e9"), At: 0}, {Color: style.Hex("#6366f1"), At: 1}},
					}))
					Box().Style(style.Width(16), style.Height(16), style.Background(style.Hex("#f59e0b")), style.ZIndex(3))
					Button("B1")
					Button("B2")
				})
				for r := range 4 {
					Row().Style(style.Height(20), style.Gap(6)).Children(func() {
						for c := range 4 {
							idx := r*4 + c
							Text(m.cells[idx]).Style(style.Width(95), style.FontSize(12), style.TextColor(m.colors[idx]))
						}
					})
				}
				Row().Style(style.Padding(4), style.Background(m.boxBg)).Children(func() {
					Text("Container bg probe").Style(style.FontSize(12))
				})
				Themed(DarkTheme()).Style(style.Padding(6)).Children(func() {
					Text(m.darkTxt).Style(style.Width(180), style.FontSize(12))
				})
				ScrollView().Style(style.Width(260), style.Height(60)).Children(func() {
					for i := range nScroll {
						Row().Style(style.Height(20)).Children(func() {
							Text(m.scrolls[i]).Style(style.Width(180), style.FontSize(12))
						})
					}
				})
				anchor := Box().Style(style.Width(40), style.Height(16), style.Background(style.Hex("#d1d5db")))
				Popover(anchor, open, func(_ Element) {
					Box().Style(style.Padding(6), style.Background(style.Hex("#fef08a"))).Children(func() {
						Text(m.popTxt).Style(style.Width(140), style.FontSize(12))
					})
				})
			})
		}
		return view, m
	}

	vP, mP := makeApp()
	vW, mW := makeApp()
	tP := NewTester(vP, 440, 380)
	tW := NewTester(vW, 440, 380)
	tW.e.checkScene = true
	tP.Frame()
	tW.Frame()

	b1, _ := tP.Find("B1")
	b2, _ := tP.Find("B2")
	rng := rand.New(rand.NewPCG(42, 1337))
	patchHits := 0
	totalNodes := len(tP.e.nodes)

	for step := range 120 {
		// Pick 1..10 random mutations per frame.
		k := 1 + rng.IntN(10)
		didMove := false
		for range k {
			switch rng.IntN(8) {
			case 0, 1: // cell text change (varying glyph lengths)
				idx := rng.IntN(nCells)
				w := words[rng.IntN(len(words))]
				mP.cells[idx].Set(w)
				mW.cells[idx].Set(w)
			case 2: // cell pure color change
				idx := rng.IntN(nCells)
				c := palette[rng.IntN(len(palette))]
				mP.colors[idx].Set(c)
				mW.colors[idx].Set(c)
			case 3: // offscreen scroll row edit
				idx := 10 + rng.IntN(nScroll-10)
				s := fmt.Sprintf("Off %d-%d", idx, step)
				mP.scrolls[idx].Set(s)
				mW.scrolls[idx].Set(s)
			case 4: // Themed subtree edit
				s := words[rng.IntN(len(words))]
				mP.darkTxt.Set(s)
				mW.darkTxt.Set(s)
			case 5: // Popover layer edit
				s := words[rng.IntN(len(words))]
				mP.popTxt.Set(s)
				mW.popTxt.Set(s)
			case 6: // container background opaque color change (or rare transparent)
				var bg style.Color
				if rng.IntN(10) == 0 {
					bg = style.Transparent
				} else {
					bg = palette[rng.IntN(len(palette))]
				}
				mP.boxBg.Set(bg)
				mW.boxBg.Set(bg)
			case 7: // hover between buttons
				if !didMove {
					pt := Point{b1.X + b1.W/2, b1.Y + b1.H/2}
					if step%2 == 1 {
						pt = Point{b2.X + b2.W/2, b2.Y + b2.H/2}
					}
					tP.MoveTo(pt)
					tW.MoveTo(pt)
					didMove = true
				}
			}
		}

		before := tP.Stats().Painted
		tP.Frame()
		dp := tP.Stats().Painted - before
		tW.Frame()

		if bad := sceneMisfit(tP.scene()); bad != "" {
			t.Fatalf("fuzz step %d misfit: %s", step, bad)
		}
		if dp <= 12 && dp < totalNodes/4 {
			patchHits++
		}
		if got, want := sceneChecksum(tP.scene()), sceneChecksum(tW.scene()); got != want {
			t.Fatalf("fuzz step %d sceneChecksum mismatch: got %x want %x (painted=%d)", step, got, want, dp)
		}
		if !bytes.Equal(tP.Image().Pix, tW.Image().Pix) {
			t.Fatalf("fuzz step %d pixels differed from whole render (painted=%d)", step, dp)
		}
	}
	if patchHits < 60 {
		t.Fatalf("tryPatchPaint engaged only %d/120 fuzz steps, expected >= 60", patchHits)
	}
}

func BenchmarkTryPatchPaint(b *testing.B) {
	b.Run("MultiLeaf8", func(b *testing.B) {
		const nRows = 40
		vals := make([]*Signal[string], nRows)
		for i := range nRows {
			vals[i] = NewSignal(fmt.Sprintf("%03d.45", i))
		}
		t := NewTester(func() {
			Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Hex("#ffffff")), style.Padding(8)).Children(func() {
				for i := range nRows {
					Row().Style(style.Height(18), style.Gap(8)).Children(func() {
						Text(fmt.Sprintf("SYM%02d", i)).Style(style.Width(64), style.Height(16), style.FontSize(12))
						Text(vals[i]).Style(style.Width(100), style.Height(16), style.FontSize(12))
						Text("+1.25%").Style(style.Width(72), style.Height(16), style.FontSize(12))
						Text("12,340").Style(style.Width(80), style.Height(16), style.FontSize(12))
					})
				}
			})
		}, 480, 760)
		t.Frame()
		pair := [2]string{"123.45", "678.9012"}
		before := t.Stats().Painted
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; b.Loop(); i++ {
			v := pair[i&1]
			for j := range 8 {
				vals[j*5].Set(v)
			}
			t.Frame()
		}
		b.ReportMetric(float64(t.Stats().Painted-before)/float64(b.N), "painted/op")
	})

	b.Run("MultiLeaf40GPU", func(b *testing.B) {
		rgba := image.NewRGBA(image.Rect(0, 0, 16, 16))
		for i := 0; i < len(rgba.Pix); i += 4 {
			rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2], rgba.Pix[i+3] = 40, 120, 220, 255
		}
		avatar := NewBitmap(rgba)
		const nRows = 40
		cells := make([][4]*Signal[string], nRows)
		for i := range nRows {
			cells[i] = [4]*Signal[string]{
				NewSignal(fmt.Sprintf("%03d.45", i)),
				NewSignal("+1.25"),
				NewSignal("+0.82%"),
				NewSignal("12340"),
			}
		}
		t := NewTester(func() {
			Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Hex("#ffffff")), style.Padding(8)).Children(func() {
				Row().Style(style.Height(20), style.Gap(8)).Children(func() {
					Image(avatar).Style(style.Width(16), style.Height(16))
					Text("Live Table").Style(style.Width(120), style.Height(16), style.FontSize(12))
				})
				for i := range nRows {
					Row().Style(style.Height(18), style.Gap(8)).Children(func() {
						Text(fmt.Sprintf("SYM%02d", i)).Style(style.Width(64), style.Height(16), style.FontSize(12))
						Text(cells[i][0]).Style(style.Width(80), style.Height(16), style.FontSize(12))
						Text(cells[i][1]).Style(style.Width(64), style.Height(16), style.FontSize(12))
						Text(cells[i][2]).Style(style.Width(72), style.Height(16), style.FontSize(12))
						Text(cells[i][3]).Style(style.Width(80), style.Height(16), style.FontSize(12))
					})
				}
			})
		}, 480, 780)
		t.Frame()
		var diff scene.Differ
		var gb gpu.Builder
		gb.Differ = &diff
		imgTex := func(*scene.Image) uintptr { return 1 }
		diff.Diff(t.scene())
		gb.Build(t.scene(), imgTex)
		diff.Remember(t.scene())

		pairs := [2][4]string{
			{"123.45", "+1.25", "+0.82%", "12340"},
			{"678.90", "-0.45", "-0.31%", "98765"},
		}
		before := t.Stats().Painted
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; b.Loop(); i++ {
			p := pairs[i&1]
			for j := range 10 {
				row := j * 4
				cells[row][0].Set(p[0])
				cells[row][1].Set(p[1])
				cells[row][2].Set(p[2])
				cells[row][3].Set(p[3])
			}
			t.Frame()
			s := t.scene()
			diff.Diff(s)
			gb.Build(s, imgTex)
			diff.Remember(s)
		}
		b.ReportMetric(float64(t.Stats().Painted-before)/float64(b.N), "painted/op")
	})

	b.Run("LocalizedGuards", func(b *testing.B) {
		rgba := image.NewRGBA(image.Rect(0, 0, 16, 16))
		for i := 0; i < len(rgba.Pix); i += 4 {
			rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2], rgba.Pix[i+3] = 40, 120, 220, 255
		}
		avatar := NewBitmap(rgba)
		grad := GradientFill(LinearGradient{
			Angle: 90,
			Stops: []GradientStop{
				{Color: style.Hex("#1e3a8a"), At: 0},
				{Color: style.Hex("#0ea5e9"), At: 1},
			},
		})
		const nRows = 120
		target := NewSignal("tick-0")
		t := NewTester(func() {
			Column().Style(style.Padding(8), style.Gap(4), style.Background(style.Hex("#ffffff"))).Children(func() {
				Row().Style(style.Height(28), style.Gap(8), grad).Children(func() {
					Image(avatar).Style(style.Width(16), style.Height(16))
					Themed(DarkTheme()).Children(func() {
						Text("Header").Style(style.FontSize(12))
					})
				})
				ScrollView().Style(style.Width(480), style.Height(300)).Children(func() {
					for i := range nRows {
						Row().Style(style.Height(22), style.Gap(8)).Children(func() {
							if i == 2 {
								Text(target).Style(style.Width(160), style.FontSize(12))
							} else {
								Text(fmt.Sprintf("Static row %03d", i)).Style(style.Width(160), style.FontSize(12))
							}
						})
					}
				})
			})
		}, 480, 360)
		t.Frame()
		pair := [2]string{"tick-A", "tick-B"}
		before := t.Stats().Painted
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; b.Loop(); i++ {
			target.Set(pair[i&1])
			t.Frame()
		}
		b.ReportMetric(float64(t.Stats().Painted-before)/float64(b.N), "painted/op")
	})

	b.Run("ContainerBg4", func(b *testing.B) {
		const nRows = 120
		bgs := make([]*Signal[style.Color], 4)
		for i := range bgs {
			bgs[i] = NewSignal(style.Hex("#e2e8f0"))
		}
		t := NewTester(func() {
			ScrollView().Style(style.Width(480), style.Height(360)).Children(func() {
				for i := range nRows {
					var row Element
					if i < len(bgs) {
						row = Row().Style(style.Height(24), style.Padding(2, 8), style.Background(bgs[i]))
					} else {
						row = Row().Style(style.Height(24), style.Padding(2, 8), style.Background(style.Hex("#f8fafc")))
					}
					row.Children(func() {
						Text(fmt.Sprintf("Row %03d", i)).Style(style.Width(160), style.FontSize(12))
						Text("Detail").Style(style.Width(80), style.FontSize(12))
					})
				}
			})
		}, 480, 360)
		t.Frame()
		pair := [2]style.Color{style.Hex("#bfdbfe"), style.Hex("#e2e8f0")}
		before := t.Stats().Painted
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; b.Loop(); i++ {
			c := pair[i&1]
			for j := range bgs {
				bgs[j].Set(c)
			}
			t.Frame()
		}
		b.ReportMetric(float64(t.Stats().Painted-before)/float64(b.N), "painted/op")
	})
}
