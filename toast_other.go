//go:build !windows || (!amd64 && !arm64)

package mygo

const startedByToast = false

func listenForToasts()                  {}
func enableToasts()                     {}
func forwardToastLaunch() bool          { return false }
func handleToastInstance([]string) bool { return false }
