package ui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/rope"
	"github.com/egoist/mygo/internal/text"
	"github.com/egoist/mygo/style"
)

func TestAccessInPlacePatchAndFallback(t *testing.T) {
	query := NewSignal("")
	showExtra := NewSignal(false)
	statusText := NewSignal("ready")
	tt := NewTester(func() {
		Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			TextInput(query).Placeholder("Search")
			Show(showExtra, func() {
				Button("Extra")
			})
			Text(statusText).Role(RoleStatus)
			Row().Style(style.Wrap(true), style.Gap(4)).Children(func() {
				for i := range 60 {
					Column().Style(style.Width(style.Px(60))).Children(func() {
						Text(fmt.Sprintf("Cell %d", i))
						Button("Go")
					})
				}
			})
		})
	}, 1000, 600)
	tt.UseScreenReader()
	tt.Frame()
	tt.Focus("Search")

	walksBefore := tt.e.accessWalks
	for _, ch := range []string{"a", "b", "c"} {
		tt.Type(ch)
		if tt.e.accessWalks != walksBefore {
			t.Fatalf("typing %q fell back to full access walk (%d -> %d)", ch, walksBefore, tt.e.accessWalks)
		}
		whole := tt.e.accessTree()
		if !sameAccess(tt.h.access, whole) {
			t.Fatalf("in-place patched access tree differs from whole tree after typing %q", ch)
		}
	}
	tt.Key(0, KeyBackspace)
	if tt.e.accessWalks != walksBefore {
		t.Fatalf("backspace fell back to full access walk (%d -> %d)", walksBefore, tt.e.accessWalks)
	}
	if !sameAccess(tt.h.access, tt.e.accessTree()) {
		t.Fatalf("in-place patched access tree differs after backspace")
	}

	// Topology change must fall back cleanly and match whole tree.
	showExtra.Set(true)
	tt.Frame()
	if tt.e.accessWalks == walksBefore {
		t.Fatalf("topology change did not trigger full reuse walk")
	}
	if !sameAccess(tt.h.access, tt.e.accessTree()) {
		t.Fatalf("access tree after Show(true) differs from whole tree")
	}

	// Live region update must fall back and announce the new status.
	tt.h.told = nil
	statusText.Set("saved")
	tt.Frame()
	if !slices.Contains(tt.h.told, "saved") {
		t.Fatalf("live region status update not announced: %v", tt.h.told)
	}
	if !sameAccess(tt.h.access, tt.e.accessTree()) {
		t.Fatalf("access tree after status update differs from whole tree")
	}
}

func TestCaretBlinkZeroAllocRestart(t *testing.T) {
	val := NewSignal("hello")
	tt := NewTester(func() { TextInput(val).Label("in") }, 300, 100)
	tt.Focus("in")
	tt.Frame()
	id := tt.e.focused
	// Warm once so cached method values turnFn/cancelFn are populated.
	tt.e.restartBlink(id)
	if tt.e.blink.cancel == nil {
		t.Fatal("blink timer not armed after restartBlink")
	}
	if allocs := testing.AllocsPerRun(20, func() {
		tt.e.restartBlink(id)
	}); allocs != 0 {
		t.Fatalf("restartBlink allocated %.1f times/op, want 0", allocs)
	}
	// Verify blink still toggles on schedule and stops cleanly.
	tt.Advance(blinkInterval)
	if tt.e.caretShown(id) {
		t.Fatal("caret did not blink off after blinkInterval")
	}
	tt.e.stopBlink(id)
	if tt.e.blink.cancel != nil {
		t.Fatal("blink cancel still set after stopBlink")
	}
}

func TestTextEditASCIIAndUnicodeGraphemes(t *testing.T) {
	// Verify Boundaries.Reset matches UAX #29 for ASCII, CRLF, combining marks, ZWJ emoji, and flags.
	cases := []struct {
		text string
		want []int
	}{
		{"", []int{0}},
		{"abc", []int{0, 1, 2, 3}},
		{"a\r\nb", []int{0, 1, 3, 4}},
		{"\r\n\r\n", []int{0, 2, 4}},
		{"e\u0301x", []int{0, 2, 3}},
		{"👩‍👩‍👧👨‍💻!", []int{0, 5, 8, 9}},
		{"🇺🇸a", []int{0, 2, 3}},
	}
	var b text.Boundaries
	for _, tc := range cases {
		b.Reset([]rune(tc.text))
		if got := b.GraphemeOffsets(); !slices.Equal(got, tc.want) {
			t.Errorf("Boundaries.Reset(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}

	// Verify single-leaf rope fast paths return exact text with 0 allocs.
	rt := rope.New("hello world")
	if got := rt.String(); got != "hello world" {
		t.Fatalf("rope.String() = %q, want %q", got, "hello world")
	}
	if got := rt.Slice(0, rt.Len()); got != "hello world" {
		t.Fatalf("rope.Slice(0, n) = %q, want %q", got, "hello world")
	}
	if allocs := testing.AllocsPerRun(20, func() {
		_ = rt.String()
		_ = rt.Slice(0, rt.Len())
	}); allocs != 0 {
		t.Fatalf("single-leaf rope String/Slice allocated %.1f times/op, want 0", allocs)
	}

	// Verify TextInput Backspace/Delete on ASCII and Unicode.
	val := NewSignal("a😀e\u0301z")
	tt := NewTester(func() { TextInput(val).Label("in") }, 300, 100)
	tt.Focus("in")
	tt.Key(0, KeyEnd)
	tt.Key(0, KeyBackspace) // deletes 'z'
	if val.Peek() != "a😀e\u0301" {
		t.Fatalf("after backspace 1: %q", val.Peek())
	}
	tt.Key(0, KeyBackspace) // deletes combining mark '\u0301' alone
	if val.Peek() != "a😀e" {
		t.Fatalf("after backspace 2: %q", val.Peek())
	}
	tt.Key(0, KeyBackspace) // deletes 'e'
	tt.Key(0, KeyBackspace) // deletes '😀'
	if val.Peek() != "a" {
		t.Fatalf("after backspace 4: %q", val.Peek())
	}
	tt.Key(0, KeyHome)
	tt.Key(0, KeyDelete) // deletes 'a' via pure-ASCII fast path
	if val.Peek() != "" {
		t.Fatalf("after delete: %q", val.Peek())
	}
}
