//go:build windows && (amd64 || arm64)

package windows

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func TestIMEEnabled(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state platform.TextInputState
		want  bool
	}{
		{"inactive", platform.TextInputState{}, false},
		{"plain", platform.TextInputState{Active: true}, true},
		{"explicitly disabled", platform.TextInputState{Active: true, NoInputMethod: true}, false},
		{"password", platform.TextInputState{Active: true, Traits: platform.TextTraits{Secure: true}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := imeEnabled(tc.state); got != tc.want {
				t.Errorf("imeEnabled = %t, want %t", got, tc.want)
			}
		})
	}
}

type imeFocusHandler struct {
	platform.WindowHandler
	onEvent func(platform.SurfaceEvent) bool
}

func (h *imeFocusHandler) SurfaceEvent(ev platform.SurfaceEvent) bool {
	if h.onEvent != nil {
		return h.onEvent(ev)
	}
	return false
}

// Moving focus into a text input inside an unhandled WM_KEYDOWN associates the
// IMM context after GetMessageW and TranslateMessage have already run for that
// key. The key must be fed to the active IME and its queued WM_CHAR suppressed
// when the IME claims it (#4954).
func TestKeyFocusTextInputEngagesIME(t *testing.T) {
	origProcess, origOpening, origOpen := imeProcessKey, imeOpening, imeIsOpen
	t.Cleanup(func() {
		imeProcessKey, imeOpening, imeIsOpen = origProcess, origOpening, origOpen
	})
	imeOpening = func(uintptr) bool { return false }
	imeIsOpen = func(uintptr) bool { return false }

	for _, tc := range []struct {
		name         string
		initIME      bool
		enableState  platform.TextInputState
		handleKey    bool
		imeClaimsKey bool
		wantIMECall  bool
		wantText     string
	}{
		{
			name:         "IME claims first character",
			enableState:  platform.TextInputState{Active: true},
			imeClaimsKey: true,
			wantIMECall:  true,
			wantText:     "",
		},
		{
			name:         "IME passes key through (English mode or layout)",
			enableState:  platform.TextInputState{Active: true},
			imeClaimsKey: false,
			wantIMECall:  true,
			wantText:     "p",
		},
		{
			name:         "handled key does not engage IME or type",
			enableState:  platform.TextInputState{Active: true},
			handleKey:    true,
			imeClaimsKey: true,
			wantIMECall:  false,
			wantText:     "",
		},
		{
			name:         "ASCII field skips IME on first character",
			enableState:  platform.TextInputState{Active: true, Traits: platform.TextTraits{Keyboard: platform.KeyboardEmail}},
			imeClaimsKey: true,
			wantIMECall:  false,
			wantText:     "p",
		},
		{
			name:         "NoInputMethod field stays non-IME and types",
			enableState:  platform.TextInputState{Active: true, NoInputMethod: true},
			imeClaimsKey: true,
			wantIMECall:  false,
			wantText:     "p",
		},
		{
			name:         "already-active IME is not re-processed",
			initIME:      true,
			enableState:  platform.TextInputState{Active: true},
			imeClaimsKey: true,
			wantIMECall:  false,
			wantText:     "p",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var imeCalls int
			var gotWP, gotLP uintptr
			imeProcessKey = func(_ uintptr, _ uint32, wp, lp uintptr) bool {
				imeCalls++
				gotWP, gotLP = wp, lp
				return tc.imeClaimsKey
			}
			var gotText string
			var s *surface
			h := &imeFocusHandler{onEvent: func(ev platform.SurfaceEvent) bool {
				switch ev.Kind {
				case platform.KeyPressed:
					s.input = tc.enableState
					s.ime = imeEnabled(tc.enableState)
					if tc.handleKey && ev.Handled != nil {
						*ev.Handled = true
					}
					return tc.handleKey
				case platform.TextInput:
					gotText += ev.Text
				}
				return false
			}}
			s = &surface{w: &window{h: h}, ime: tc.initIME}

			const lp = uintptr(0x19<<16 | 1) // scancode for P
			s.message(1, wmKeyDown, 'P', lp)
			s.message(1, wmChar, 'p', lp)

			if wantCalls := 0; tc.wantIMECall {
				wantCalls = 1
				if imeCalls != wantCalls || gotWP != 'P' || gotLP != lp {
					t.Errorf("imeProcessKey calls=%d wp=0x%X lp=0x%X, want 1 wp=0x%X lp=0x%X", imeCalls, gotWP, gotLP, 'P', lp)
				}
			} else if imeCalls != 0 {
				t.Errorf("imeProcessKey called %d times, want 0", imeCalls)
			}
			if gotText != tc.wantText {
				t.Errorf("TextInput = %q, want %q", gotText, tc.wantText)
			}
		})
	}
}

// Multi-process TSF IMEs (such as WeType) may open a newly associated IMM
// context asynchronously and send IMN_SETOPENSTATUS several milliseconds after
// ImmAssociateContextEx. Verify that the first character (and any fast
// follow-up typing) is held until IMN_SETOPENSTATUS opens the context and fed
// to the IME, or flushed in order on timer expiry / non-typing input (#4954).
func TestKeyFocusTextInputAsyncIMEOpen(t *testing.T) {
	origProcess, origOpening, origOpen := imeProcessKey, imeOpening, imeIsOpen
	t.Cleanup(func() {
		imeProcessKey, imeOpening, imeIsOpen = origProcess, origOpening, origOpen
	})

	const (
		lpP = uintptr(0x19<<16 | 1)
		lpI = uintptr(0x17<<16 | 1)
		lpB = uintptr(0x0E<<16 | 1)
	)

	newFixture := func() (*surface, *[]string) {
		var events []string
		var s *surface
		h := &imeFocusHandler{onEvent: func(ev platform.SurfaceEvent) bool {
			switch ev.Kind {
			case platform.KeyPressed:
				if !s.ime {
					s.input = platform.TextInputState{Active: true}
					s.ime = true
				}
				events = append(events, fmt.Sprintf("key:%d", ev.Key))
			case platform.TextInput:
				events = append(events, "text:"+ev.Text)
			case platform.SurfaceBlur:
				events = append(events, "blur")
			}
			return false
		}}
		s = &surface{w: &window{h: h}}
		return s, &events
	}

	t.Run("IMN_SETOPENSTATUS replays deferred key to IME", func(t *testing.T) {
		open := false
		var replayed []uintptr
		imeOpening = func(uintptr) bool { return !open }
		imeIsOpen = func(uintptr) bool { return open }
		imeProcessKey = func(_ uintptr, _ uint32, wp, _ uintptr) bool {
			if !open {
				return false
			}
			replayed = append(replayed, wp)
			return true
		}

		s, events := newFixture()
		s.message(1, wmKeyDown, 'P', lpP)
		s.message(1, wmChar, 'p', lpP)
		if len(s.pendingIME) != 1 {
			t.Fatalf("pendingIME = %d, want 1", len(s.pendingIME))
		}
		// Closing notification must not flush prematurely.
		s.message(1, wmImeNotify, imnSetOpenStatus, 0)
		if len(s.pendingIME) != 1 {
			t.Fatalf("pendingIME after closed notify = %d, want 1", len(s.pendingIME))
		}

		// IME opens asynchronously.
		open = true
		s.message(1, wmImeNotify, imnSetOpenStatus, 0)

		if len(s.pendingIME) != 0 {
			t.Fatalf("pendingIME after open = %d, want 0", len(s.pendingIME))
		}
		if len(replayed) != 1 || replayed[0] != 'P' {
			t.Fatalf("replayed = %v, want ['P']", replayed)
		}
		for _, ev := range *events {
			if len(ev) >= 5 && ev[:5] == "text:" {
				t.Errorf("unexpected raw TextInput event %q", ev)
			}
		}
	})

	t.Run("two fast keys replay in order when IME opens", func(t *testing.T) {
		open := false
		var replayed []uintptr
		imeOpening = func(uintptr) bool { return !open }
		imeIsOpen = func(uintptr) bool { return open }
		imeProcessKey = func(_ uintptr, _ uint32, wp, _ uintptr) bool {
			if !open {
				return false
			}
			replayed = append(replayed, wp)
			return true
		}

		s, events := newFixture()
		s.message(1, wmKeyDown, 'P', lpP)
		s.message(1, wmChar, 'p', lpP)
		s.message(1, wmKeyDown, 'I', lpI)
		s.message(1, wmChar, 'i', lpI)
		if len(s.pendingIME) != 2 {
			t.Fatalf("pendingIME = %d, want 2", len(s.pendingIME))
		}

		open = true
		s.message(1, wmImeNotify, imnSetOpenStatus, 0)

		if len(replayed) != 2 || replayed[0] != 'P' || replayed[1] != 'I' {
			t.Fatalf("replayed = %v, want ['P', 'I']", replayed)
		}
		for _, ev := range *events {
			if len(ev) >= 5 && ev[:5] == "text:" {
				t.Errorf("unexpected raw TextInput event %q", ev)
			}
		}
	})

	t.Run("timer expiry flushes buffered ASCII text when IME stays closed", func(t *testing.T) {
		imeOpening = func(uintptr) bool { return true }
		imeIsOpen = func(uintptr) bool { return false }
		imeProcessKey = func(uintptr, uint32, uintptr, uintptr) bool { return false }

		s, events := newFixture()
		s.message(1, wmKeyDown, 'P', lpP)
		s.message(1, wmChar, 'p', lpP)
		s.message(1, wmTimer, timerIMEOpen, 0)

		if len(s.pendingIME) != 0 {
			t.Fatalf("pendingIME = %d, want 0", len(s.pendingIME))
		}
		want := []string{fmt.Sprintf("key:%d", platform.KeyP), "text:p"}
		if len(*events) != len(want) || (*events)[0] != want[0] || (*events)[1] != want[1] {
			t.Fatalf("events = %v, want %v", *events, want)
		}
	})

	t.Run("non-typing key flushes pending text before KeyPressed", func(t *testing.T) {
		imeOpening = func(uintptr) bool { return true }
		imeIsOpen = func(uintptr) bool { return false }
		imeProcessKey = func(uintptr, uint32, uintptr, uintptr) bool { return false }

		s, events := newFixture()
		s.message(1, wmKeyDown, 'P', lpP)
		s.message(1, wmChar, 'p', lpP)
		s.message(1, wmKeyDown, 0x08, lpB) // Backspace

		want := []string{fmt.Sprintf("key:%d", platform.KeyP), "text:p", fmt.Sprintf("key:%d", platform.KeyBackspace)}
		if len(*events) != len(want) {
			t.Fatalf("events = %v, want %v", *events, want)
		}
		for i := range want {
			if (*events)[i] != want[i] {
				t.Errorf("events[%d] = %q, want %q (all=%v)", i, (*events)[i], want[i], *events)
			}
		}
	})

	t.Run("WM_KILLFOCUS flushes pending text before SurfaceBlur", func(t *testing.T) {
		imeOpening = func(uintptr) bool { return true }
		imeIsOpen = func(uintptr) bool { return false }
		imeProcessKey = func(uintptr, uint32, uintptr, uintptr) bool { return false }

		s, events := newFixture()
		s.message(1, wmKeyDown, 'P', lpP)
		s.message(1, wmChar, 'p', lpP)
		s.message(1, wmKillFocus, 0, 0)

		want := []string{fmt.Sprintf("key:%d", platform.KeyP), "text:p", "blur"}
		if len(*events) != len(want) {
			t.Fatalf("events = %v, want %v", *events, want)
		}
		for i := range want {
			if (*events)[i] != want[i] {
				t.Errorf("events[%d] = %q, want %q (all=%v)", i, (*events)[i], want[i], *events)
			}
		}
	})

	t.Run("IMN_SETOPENSTATUS before queued WM_CHAR suppresses raw char", func(t *testing.T) {
		open := false
		var replayed []uintptr
		imeOpening = func(uintptr) bool { return !open }
		imeIsOpen = func(uintptr) bool { return open }
		imeProcessKey = func(_ uintptr, _ uint32, wp, _ uintptr) bool {
			if !open {
				return false
			}
			replayed = append(replayed, wp)
			return true
		}

		s, events := newFixture()
		const lpC = uintptr(0x2E<<16 | 1)
		s.message(1, wmKeyDown, 'C', lpC)
		// Sent IMN_SETOPENSTATUS arrives before the posted WM_CHAR for 'C'.
		open = true
		s.message(1, wmImeNotify, imnSetOpenStatus, 0)
		s.message(1, wmChar, 'c', lpC)

		if len(s.pendingIME) != 0 {
			t.Fatalf("pendingIME = %d, want 0", len(s.pendingIME))
		}
		if len(replayed) != 1 || replayed[0] != 'C' {
			t.Fatalf("replayed = %v, want ['C']", replayed)
		}
		for _, ev := range *events {
			if len(ev) >= 5 && ev[:5] == "text:" {
				t.Errorf("unexpected raw TextInput event %q (would duplicate first char before composition)", ev)
			}
		}
	})

	t.Run("IMN_SETOPENSTATUS before second WM_CHAR suppresses it too", func(t *testing.T) {
		open := false
		var replayed []uintptr
		imeOpening = func(uintptr) bool { return !open }
		imeIsOpen = func(uintptr) bool { return open }
		imeProcessKey = func(_ uintptr, _ uint32, wp, _ uintptr) bool {
			if !open {
				return false
			}
			replayed = append(replayed, wp)
			return true
		}

		s, events := newFixture()
		const (
			lpC = uintptr(0x2E<<16 | 1)
			lpE = uintptr(0x12<<16 | 1)
		)
		s.message(1, wmKeyDown, 'C', lpC)
		s.message(1, wmChar, 'c', lpC)
		s.message(1, wmKeyDown, 'E', lpE)
		open = true
		s.message(1, wmImeNotify, imnSetOpenStatus, 0)
		s.message(1, wmChar, 'e', lpE)

		if len(replayed) != 2 || replayed[0] != 'C' || replayed[1] != 'E' {
			t.Fatalf("replayed = %v, want ['C', 'E']", replayed)
		}
		for _, ev := range *events {
			if len(ev) >= 5 && ev[:5] == "text:" {
				t.Errorf("unexpected raw TextInput event %q", ev)
			}
		}
	})

	t.Run("IMN_SETOPENSTATUS before WM_CHAR delivers char once if IME declines", func(t *testing.T) {
		open := false
		imeOpening = func(uintptr) bool { return !open }
		imeIsOpen = func(uintptr) bool { return open }
		imeProcessKey = func(uintptr, uint32, uintptr, uintptr) bool { return false }

		s, events := newFixture()
		const lpC = uintptr(0x2E<<16 | 1)
		s.message(1, wmKeyDown, 'C', lpC)
		open = true
		s.message(1, wmImeNotify, imnSetOpenStatus, 0)
		s.message(1, wmChar, 'c', lpC)

		want := []string{fmt.Sprintf("key:%d", platform.KeyC), "text:c"}
		if len(*events) != len(want) || (*events)[0] != want[0] || (*events)[1] != want[1] {
			t.Fatalf("events = %v, want %v", *events, want)
		}
	})

	t.Run("IME opening during imeOpening check processes key immediately", func(t *testing.T) {
		open := false
		var replayed []uintptr
		imeOpening = func(uintptr) bool {
			// Simulate IMN_SETOPENSTATUS arriving while COM STA call runs.
			open = true
			return true
		}
		imeIsOpen = func(uintptr) bool { return open }
		imeProcessKey = func(_ uintptr, _ uint32, wp, _ uintptr) bool {
			if !open {
				return false
			}
			replayed = append(replayed, wp)
			return true
		}

		s, events := newFixture()
		const lpC = uintptr(0x2E<<16 | 1)
		s.message(1, wmKeyDown, 'C', lpC)
		s.message(1, wmChar, 'c', lpC)

		if len(s.pendingIME) != 0 {
			t.Fatalf("pendingIME = %d, want 0 (must not strand key after IME opened)", len(s.pendingIME))
		}
		if len(replayed) != 1 || replayed[0] != 'C' {
			t.Fatalf("replayed = %v, want ['C']", replayed)
		}
		for _, ev := range *events {
			if len(ev) >= 5 && ev[:5] == "text:" {
				t.Errorf("unexpected raw TextInput event %q", ev)
			}
		}
	})

	t.Run("intervening VK_PROCESSKEY before queued WM_CHAR still suppresses it", func(t *testing.T) {
		open := false
		imeOpening = func(uintptr) bool { return !open }
		imeIsOpen = func(uintptr) bool { return open }
		imeProcessKey = func(_ uintptr, _ uint32, _ uintptr, _ uintptr) bool { return open }

		s, events := newFixture()
		const lpC = uintptr(0x2E<<16 | 1)
		s.message(1, wmKeyDown, 'C', lpC)
		open = true
		s.message(1, wmImeNotify, imnSetOpenStatus, 0)
		// Some IMEs/bridges send a VK_PROCESSKEY WM_KEYDOWN before the
		// posted WM_CHAR from the original TranslateMessage is dequeued.
		s.message(1, wmKeyDown, vkProcessKey, lpC)
		s.message(1, wmChar, 'c', lpC)

		for _, ev := range *events {
			if len(ev) >= 5 && ev[:5] == "text:" {
				t.Errorf("unexpected raw TextInput event %q", ev)
			}
		}
		// A later normal keypress with the same scancode still types.
		s.message(1, wmKeyDown, 'C', lpC)
		s.message(1, wmChar, 'c', lpC)
		found := false
		for _, ev := range *events {
			if ev == "text:c" {
				found = true
			}
		}
		if !found {
			t.Errorf("expected subsequent normal 'C' keypress to deliver text:c, got %v", *events)
		}
	})
}
