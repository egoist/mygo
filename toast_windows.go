//go:build windows && (amd64 || arm64)

package mygo

import (
	"os"

	win "github.com/egoist/mygo/internal/windows"
)

// Installed under App.mu before Run and immutable once Run begins.
// Apps without startup listeners need no code to handle a protocol launch.
var linkedToastLaunch func() bool
var linkedToastInstance func([]string) bool

// A cold launch carries only a one-use URI. Never replay it as a deep link,
// file or Relaunch argument. Only the main thread accesses this flag.
var startedByToast bool

func forwardToastLaunch() bool {
	return linkedToastLaunch != nil && linkedToastLaunch()
}

func handleToastInstance(args []string) bool {
	return linkedToastInstance != nil && linkedToastInstance(args)
}

func prepareToastLaunch(args []string, second bool) bool {
	if len(args) != 3 || args[0] != "--" || args[1] != "mygo-toast" {
		return false
	}
	b, ok := backend().(*win.Backend)
	if !ok {
		return false
	}
	handled, deliver := win.PrepareToastLaunch(b, appID(), args, second)
	if deliver == nil {
		return handled
	}
	if second {
		// Already on the first instance's main thread after Ready. Consume
		// before application callbacks can focus windows or clear notifications.
		deliver()
		return true
	}
	startedByToast = true
	App.WhenReady(deliver)
	return false
}

// A click can start a fresh process before it shows its first notification.
func listenForToasts() {
	App.mu.Lock()
	if App.running || linkedToastLaunch != nil {
		App.mu.Unlock()
		return
	}
	linkedToastLaunch = func() bool {
		if !prepareToastLaunch(os.Args[1:], false) {
			return false
		}
		// A relay never reached Ready. Release the backend without running
		// normal shutdown callbacks against an uninitialized application.
		stopSecondInstances()
		backendExiting()
		loop.shutdown()
		return true
	}
	linkedToastInstance = func(args []string) bool { return prepareToastLaunch(args, true) }
	App.mu.Unlock()
	App.WhenReady(enableToasts)
}

// Called on the main thread. Keep WinRT and the COM server out of apps
// that never use notifications, and leave apptest's backend alone.
func enableToasts() {
	if b, ok := backend().(*win.Backend); ok {
		win.StartToasts(b, appID, linkedToastLaunch != nil)
	}
}
