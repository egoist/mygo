//go:build windows && (amd64 || arm64)

package windows

import (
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
	origProcess := imeProcessKey
	t.Cleanup(func() { imeProcessKey = origProcess })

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
