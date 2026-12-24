//go:build linux && !android && (amd64 || arm64 || loong64)

package audiocapture

import "testing"

func TestSafePulseName(t *testing.T) {
	for _, s := range []string{"default", "alsa_input.usb-test-1.analog-stereo", "mygo_voice_abc_source"} {
		if !safePulseName(s) {
			t.Errorf("rejected %q", s)
		}
	}
	for _, s := range []string{"", "a b", "x=a", "a\"", "a'", "a\\b", "a\nb", "a;b"} {
		if safePulseName(s) {
			t.Errorf("accepted %q", s)
		}
	}
}
