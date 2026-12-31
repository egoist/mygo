package text

import (
	"errors"
	"testing"
)

// Engines sharing a host's registry register a font with it once, however
// many Systems New makes replay it (#3361), and each still learns its
// family.
func TestHostFontsRegisterOnce(t *testing.T) {
	var h hostFonts
	calls := 0
	add := func(data []byte, family string) (string, error) {
		calls++
		if family == "" {
			return "font1", nil
		}
		return family, nil
	}
	font := []byte("font data")
	for range 3 {
		name, err := h.register(append([]byte(nil), font...), "Brand", add)
		if err != nil || name != "Brand" {
			t.Fatalf("register = %q, %v", name, err)
		}
	}
	if calls != 1 {
		t.Errorf("the host read the same font %d times, want 1", calls)
	}
	// Other data under the family, and the same data without one, are
	// fonts of their own.
	h.register([]byte("bold data"), "Brand", add)
	if name, _ := h.register(font, "", add); name != "font1" {
		t.Errorf("unnamed font = %q, want the host's name", name)
	}
	h.register(font, "", add)
	if calls != 3 {
		t.Errorf("the host read %d fonts, want 3", calls)
	}
}

// A font the host failed to read is tried again.
func TestHostFontsRetryFailure(t *testing.T) {
	var h hostFonts
	fail := true
	calls := 0
	add := func(data []byte, family string) (string, error) {
		calls++
		if fail {
			return "", errors.New("no host")
		}
		return family, nil
	}
	if _, err := h.register([]byte("x"), "A", add); err == nil {
		t.Fatal("no error from a failed registration")
	}
	fail = false
	if name, err := h.register([]byte("x"), "A", add); err != nil || name != "A" {
		t.Fatalf("register = %q, %v", name, err)
	}
	if calls != 2 {
		t.Errorf("host calls = %d, want 2", calls)
	}
}

func TestHostFontsUnregister(t *testing.T) {
	var h hostFonts
	adds, removes := 0, 0
	add := func(data []byte, family string) (string, error) {
		adds++
		return family, nil
	}
	remove := func(family string) error {
		removes++
		return nil
	}
	if _, err := h.register([]byte("a"), "Brand", add); err != nil {
		t.Fatal(err)
	}
	if _, err := h.register([]byte("b"), "Keep", add); err != nil {
		t.Fatal(err)
	}
	// Unknown family does not call the host.
	if err := h.unregister("Unknown", remove); err != nil {
		t.Fatal(err)
	}
	if removes != 0 {
		t.Fatalf("removes = %d, want 0", removes)
	}
	// Case-insensitive match removes Brand and keeps Keep.
	if err := h.unregister("brand", remove); err != nil {
		t.Fatal(err)
	}
	if removes != 1 {
		t.Fatalf("removes = %d, want 1", removes)
	}
	if len(h.fonts) != 1 || h.fonts[0].name != "Keep" {
		t.Fatalf("remaining fonts = %+v, want Keep only", h.fonts)
	}
	// Re-registering Brand calls add again.
	if _, err := h.register([]byte("a"), "Brand", add); err != nil {
		t.Fatal(err)
	}
	if adds != 3 {
		t.Fatalf("adds = %d, want 3", adds)
	}
}
