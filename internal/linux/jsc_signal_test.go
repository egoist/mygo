//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

func TestJSCGCSignal(t *testing.T) {
	for _, c := range []struct {
		name string
		env  string
		free bool
		want string
	}{
		{"unset and free", "", true, "34"},
		{"unset and unavailable", "", false, ""},
		{"user set", "12", true, ""},
		{"user set and unavailable", "35", false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			getenv := func(k string) string {
				if k == "JSC_SIGNAL_FOR_GC" {
					return c.env
				}
				return ""
			}
			var probed int
			free := func(sig int) bool {
				probed = sig
				return c.free
			}
			if got := jscGCSignal(getenv, free); got != c.want {
				t.Errorf("jscGCSignal = %q, want %q", got, c.want)
			}
			if c.env != "" && probed != 0 {
				t.Errorf("probed signal %d despite JSC_SIGNAL_FOR_GC=%q", probed, c.env)
			}
			if c.env == "" && probed != jscGCSig {
				t.Errorf("probed signal %d, want %d", probed, jscGCSig)
			}
		})
	}
}

func TestSignalFree(t *testing.T) {
	// Go's runtime installs its handler on SIGUSR1 at startup, so signalFree
	// must report it as in use.
	if signalFree(int(syscall.SIGUSR1)) {
		t.Errorf("signalFree(SIGUSR1) = true, want false")
	}
	// Invalid signal numbers must be rejected by sigaction.
	if signalFree(0) || signalFree(-1) {
		t.Errorf("signalFree accepted an invalid signal number")
	}
}

func TestWebKitNoSignalOverrideWarning(t *testing.T) {
	if os.Getenv("MYGO_TEST_JSC_SIGNAL_CHILD") == "1" {
		if err := loadWebKit(); err != nil {
			t.Skipf("WebKitGTK unavailable: %v", err)
		}
		usr1Before, ok := signalHandler(int(syscall.SIGUSR1))
		if !ok || usr1Before == 0 {
			t.Fatalf("SIGUSR1 handler before init = (%#x, %v), want Go's handler", usr1Before, ok)
		}
		if sig := jscGCSignal(os.Getenv, signalFree); sig != "" {
			_ = os.Setenv("JSC_SIGNAL_FOR_GC", sig)
		}
		var wtfInit func()
		if !bind(libJSC, &wtfInit, "_ZN3WTF10initializeEv") {
			t.Skip("WTF::initialize symbol not exported")
		}
		wtfInit()
		usr1After, ok := signalHandler(int(syscall.SIGUSR1))
		if !ok || usr1After != usr1Before {
			t.Fatalf("SIGUSR1 handler changed: %#x -> %#x", usr1Before, usr1After)
		}
		if signalFree(jscGCSig) {
			t.Fatalf("signal %d still SIG_DFL after WTF::initialize", jscGCSig)
		}
		return
	}

	if !signalFree(jscGCSig) {
		t.Skip("signal 34 is not free on this libc")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestWebKitNoSignalOverrideWarning$")
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "JSC_SIGNAL_FOR_GC=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "MYGO_TEST_JSC_SIGNAL_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child failed: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "Overriding existing handler for signal") {
		t.Fatalf("unexpected WebKit signal warning:\n%s", out)
	}
}
