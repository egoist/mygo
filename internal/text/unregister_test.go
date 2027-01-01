package text

import (
	"math"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

func hasRegisteredFamily(fams []FontFamily, name string) bool {
	for _, f := range fams {
		if f.Registered && strings.EqualFold(f.Name, name) {
			return true
		}
	}
	return false
}

// TestUnregisterFont checks removing a registered font family from a System:
// it disappears from FontFamilies, text falls back to another font, other
// registered families stay intact, unknown/empty removals are no-ops, and
// re-registering the same family name with a different font works (#4224).
func TestUnregisterFont(t *testing.T) {
	const (
		famA = "MyGo Test Unregister A"
		famB = "MyGo Test Unregister B"
	)
	s := newSystem()
	defer s.CloseEngine()

	// Unregistering empty or unknown family is a no-op.
	if err := s.UnregisterFont(""); err != nil {
		t.Fatalf("UnregisterFont empty: %v", err)
	}
	if err := s.UnregisterFont("No Such Font Family Ever"); err != nil {
		t.Fatalf("UnregisterFont unknown: %v", err)
	}

	if err := s.RegisterFont(slices.Clone(gomono.TTF), famA); err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterFont(slices.Clone(gomono.TTF), famB); err != nil {
		t.Fatal(err)
	}

	isMono := func(family string) bool {
		wi := s.Layout(Params{Text: "iiiiiiii", Style: Style{Size: 20, Family: family}}).Lines[0].Width
		wm := s.Layout(Params{Text: "mmmmmmmm", Style: Style{Size: 20, Family: family}}).Lines[0].Width
		return math.Abs(float64(wi-wm)) < 0.5
	}

	if !isMono(famA) || !isMono(famB) {
		t.Fatalf("registered mono fonts did not lay out monospaced: A=%v B=%v", isMono(famA), isMono(famB))
	}
	if fams := s.FontFamilies(); !hasRegisteredFamily(fams, famA) || !hasRegisteredFamily(fams, famB) {
		t.Fatalf("FontFamilies missing registered families")
	}

	// Unregister famA case-insensitively.
	if err := s.UnregisterFont(strings.ToLower(famA)); err != nil {
		t.Fatal(err)
	}
	if fams := s.FontFamilies(); hasRegisteredFamily(fams, famA) {
		t.Errorf("FontFamilies still lists unregistered family %q", famA)
	} else if !hasRegisteredFamily(fams, famB) {
		t.Errorf("FontFamilies dropped unrelated family %q", famB)
	}
	if isMono(famA) {
		t.Errorf("unregistered family %q still laid out monospaced instead of falling back", famA)
	}
	if !isMono(famB) {
		t.Errorf("unrelated family %q stopped laying out monospaced", famB)
	}

	// Re-register famA with a proportional font (goregular) and then mono again.
	if err := s.RegisterFont(slices.Clone(goregular.TTF), famA); err != nil {
		t.Fatal(err)
	}
	if isMono(famA) {
		t.Errorf("re-registered proportional %q laid out monospaced", famA)
	}
	if err := s.UnregisterFont(famA); err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterFont(slices.Clone(gomono.TTF), famA); err != nil {
		t.Fatal(err)
	}
	if !isMono(famA) {
		t.Errorf("re-registered mono %q did not lay out monospaced", famA)
	}
	if err := s.UnregisterFont(famA); err != nil {
		t.Fatal(err)
	}
	if err := s.UnregisterFont(famB); err != nil {
		t.Fatal(err)
	}
}

// TestUnregisterFontOwnFamily checks registering a font with family == ""
// (using its own internal family name) and unregistering it by that name.
func TestUnregisterFontOwnFamily(t *testing.T) {
	s := newSystem()
	defer s.CloseEngine()

	data := slices.Clone(gomono.TTF)
	ownNames := fontFamilyNames(data)
	if len(ownNames) == 0 {
		t.Fatal("gomono.TTF has no family name")
	}
	own := ownNames[0]

	if err := s.RegisterFont(data, ""); err != nil {
		t.Fatal(err)
	}
	if !hasRegisteredFamily(s.FontFamilies(), own) {
		t.Fatalf("FontFamilies missing own family %q", own)
	}
	if err := s.UnregisterFont(own); err != nil {
		t.Fatal(err)
	}
	if hasRegisteredFamily(s.FontFamilies(), own) {
		t.Errorf("FontFamilies still lists unregistered own family %q", own)
	}
}

// TestUnregisterAppFontAcrossSystems verifies that UnregisterAppFont removes
// a font from Shared, from already-created apart Systems, from newly created
// apart Systems, and drops the font's []byte data from appFonts (#4224).
func TestUnregisterAppFontAcrossSystems(t *testing.T) {
	const family = "MyGo Test App Unregister Mono"
	data := slices.Clone(gomono.TTF)
	t.Cleanup(func() { _ = UnregisterAppFont(family) })

	existing := New()
	defer existing.CloseEngine()

	if err := RegisterAppFont(data, family); err != nil {
		t.Fatal(err)
	}

	isMono := func(s *System) bool {
		wi := s.Layout(Params{Text: "iiiiiiii", Style: Style{Size: 20, Family: family}}).Lines[0].Width
		wm := s.Layout(Params{Text: "mmmmmmmm", Style: Style{Size: 20, Family: family}}).Lines[0].Width
		return math.Abs(float64(wi-wm)) < 0.5
	}

	if !isMono(Shared()) {
		t.Fatal("Shared did not use registered app font")
	}
	if !isMono(existing) {
		t.Fatal("existing apart System did not pick up registered app font")
	}

	seqBefore := UnregisterSeq()
	if err := UnregisterAppFont(family); err != nil {
		t.Fatal(err)
	}
	if UnregisterSeq() <= seqBefore {
		t.Errorf("UnregisterSeq did not advance: %d <= %d", UnregisterSeq(), seqBefore)
	}

	// Verify appFonts retains no reference to the unregistered font's data.
	appFonts.mu.Lock()
	for _, f := range appFonts.fonts {
		if strings.EqualFold(f.family, family) {
			appFonts.mu.Unlock()
			t.Fatalf("appFonts.fonts still holds %q", family)
		}
	}
	for _, op := range appFonts.log {
		if !op.unregister && strings.EqualFold(op.family, family) && op.data != nil {
			appFonts.mu.Unlock()
			t.Fatalf("appFonts.log still retains data for unregistered %q", family)
		}
	}
	appFonts.mu.Unlock()

	if hasRegisteredFamily(Shared().FontFamilies(), family) {
		t.Errorf("Shared().FontFamilies() still lists %q", family)
	}
	if isMono(Shared()) {
		t.Errorf("Shared() still lays out %q monospaced after unregister", family)
	}
	if hasRegisteredFamily(existing.FontFamilies(), family) {
		t.Errorf("existing apart System still lists %q", family)
	}
	if isMono(existing) {
		t.Errorf("existing apart System still lays out %q monospaced after unregister", family)
	}

	fresh := New()
	defer fresh.CloseEngine()
	if hasRegisteredFamily(fresh.FontFamilies(), family) {
		t.Errorf("fresh apart System lists already-unregistered %q", family)
	}
	if isMono(fresh) {
		t.Errorf("fresh apart System lays out already-unregistered %q monospaced", family)
	}
}
