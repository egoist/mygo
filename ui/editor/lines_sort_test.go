package editor

import (
	"slices"
	"strings"
	"testing"
)

func TestCompareLowercase(t *testing.T) {
	// Unicode simple lowercase, not Unicode case folding. In particular,
	// final sigma and dotless i must remain distinct.
	values := []string{
		"", "A", "a", "A!", "a!", "Σ", "σ", "ς", "İ", "i", "ı",
		"K", "K", "k", "ẞ", "ß", "😀", "𐐀", "𐐨", "\x00", "\x00A",
		"\xff", "\ufffd", "\xc0\x80", "\xed\xa0\x80",
	}
	for _, a := range values {
		for _, b := range values {
			want := strings.Compare(strings.ToLower(a), strings.ToLower(b))
			if got := compareLowercase(a, b); got != want {
				t.Fatalf("compareLowercase(%q, %q) = %d, want %d", a, b, got, want)
			}
		}
	}

	// Move a differing rune or invalid encoding across chunk boundaries,
	// including a prefix ending inside a rune on only one side.
	pairs := [][2]string{
		{"😀z", "😁a"},
		{"語a", "語B"},
		{"Kz", "Ka"},
		{"İz", "ia"},
		{"\xf0\x9f\x98", "😀"},
		{"\xf0\x9f\x98A", "😀"},
		{"\xc2\x80", "\xc2"},
		{"\x80\xff", "\x80\xfe"},
		{strings.Repeat("\x80", 128) + "\x80a", strings.Repeat("\x80", 128) + "\x81b"},
	}
	for _, pair := range pairs {
		for n := range 128 {
			prefix := strings.Repeat("A", n)
			a, b := prefix+pair[0], prefix+pair[1]
			want := strings.Compare(strings.ToLower(a), strings.ToLower(b))
			if got := compareLowercase(a, b); got != want {
				t.Fatalf("compareLowercase(%q, %q) = %d, want %d", a, b, got, want)
			}
			if got := compareLowercase(b, a); got != -want {
				t.Fatalf("reverse comparison of %q, %q = %d, want %d", a, b, got, -want)
			}
		}
	}
}

func FuzzCompareLowercase(f *testing.F) {
	f.Add("", "")
	f.Add("LongCommonPrefix😀Z", "LongCommonPrefix😀a")
	f.Add("ΣKİẞ", "σkiß")
	f.Add("123456789012345\xc2", "123456789012345\xc2\x80")
	f.Add(strings.Repeat("\x80", 64)+"A", strings.Repeat("\x80", 64)+"b")
	f.Fuzz(func(t *testing.T, a, b string) {
		want := strings.Compare(strings.ToLower(a), strings.ToLower(b))
		if got := compareLowercase(a, b); got != want {
			t.Fatalf("compareLowercase(%q, %q) = %d, want %d", a, b, got, want)
		}
	})
}

func TestSortLinesCaseInsensitiveStable(t *testing.T) {
	before := "[z\nA\na\nK\nK\nk\nΣ\nσ\nς\nİ\ni\nI\nZ]"
	after := "[A\na\nİ\ni\nI\nK\nK\nk\nz\nZ\nς\nΣ\nσ]"
	ct := newEditorTest(t, "", before)
	ct.run(SortLinesCaseInsensitive)
	ct.want(after)
	ct.run(Undo)
	ct.want(before)
	ct.run(Redo)
	ct.want(after)
}

func TestSortLinesCaseInsensitiveSelections(t *testing.T) {
	before := "[b\nA]\nseparator\n[Z\nz\nB]"
	after := "[A\nb]\nseparator\n[B\nZ\nz]"
	ct := newEditorTest(t, "", before)
	ct.run(SortLinesCaseInsensitive)
	ct.want(after)
	ct.run(Undo)
	ct.want(before)
	ct.run(Redo)
	ct.want(after)
}

func TestCompareLowercaseSortNoAlloc(t *testing.T) {
	prefix := strings.Repeat("Ab語😀", 32)
	lines := []string{"ABC", "abc", "Σ", "σ", "ς", "K", "K", "\xff", "\ufffd", prefix + "z", prefix + "A", prefix + "a"}
	work := make([]string, len(lines))
	if got := testing.AllocsPerRun(20, func() {
		copy(work, lines)
		slices.SortStableFunc(work, compareLowercase)
	}); got != 0 {
		t.Fatalf("case-insensitive sort allocated %v times", got)
	}
}
