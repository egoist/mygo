//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"strconv"

	"github.com/ebitengine/purego"
)

// WebKitGTK's JavaScriptCore suspends threads for garbage collection with a
// POSIX signal, SIGUSR1 (10) by default. Go's runtime installs its own handler
// on every _SigNotify signal at startup (SIGUSR1, SIGUSR2 and 35..64), so
// JavaScriptCore logs "Overriding existing handler for signal 10. Set
// JSC_SIGNAL_FOR_GC if you want WebKit to use a different signal" and replaces
// Go's handler with one that lacks SA_ONSTACK.
//
// Go leaves signal 34 untouched because musl reserves it for SIGSYNCCALL
// (_SigSetStack). On glibc, 34 is SIGRTMIN: unused and accepted by sigaction.
// Probing through libc's sigaction (the same function WebKit calls) finds
// SIG_DFL on glibc and fails with EINVAL on musl, so Init sets
// JSC_SIGNAL_FOR_GC=34 before GTK starts whenever the user did not set it and
// signal 34 is free.

const jscGCSig = 34

// jscGCSignal returns the numeric value Init should assign to
// JSC_SIGNAL_FOR_GC, or "" when the user already set it or signal 34 is not
// free.
func jscGCSignal(getenv func(string) string, free func(int) bool) string {
	if getenv("JSC_SIGNAL_FOR_GC") != "" {
		return ""
	}
	if !free(jscGCSig) {
		return ""
	}
	return strconv.Itoa(jscGCSig)
}

// signalHandler queries libc's sigaction for sig and reports its sa_handler
// address and whether the call succeeded.
func signalHandler(sig int) (uintptr, bool) {
	var sigaction func(sig int32, act, old *uintptr) int32
	if !bind(purego.RTLD_DEFAULT, &sigaction, "sigaction") {
		return 0, false
	}
	// struct sigaction is 152 bytes on linux/amd64 and linux/arm64 (glibc and
	// musl), with sa_handler as the first uintptr field (SIG_DFL == 0).
	var old [32]uintptr
	if sigaction(int32(sig), nil, &old[0]) != 0 {
		return 0, false
	}
	return old[0], true
}

// signalFree reports whether libc's sigaction accepts sig and currently has
// SIG_DFL (0) installed for it.
func signalFree(sig int) bool {
	h, ok := signalHandler(sig)
	return ok && h == 0
}
