//go:build linux && !android

package mygo

import (
	"os/exec"
	"strings"
	"testing"
)

// TestMyGoDRMNoPurego ensures that a -tags mygo_drm build of the core
// framework and native UI toolkit imports zero purego packages, keeping
// CGO_ENABLED=0 embedded Linux builds 100% statically linked without libdl.so.2.
func TestMyGoDRMNoPurego(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "-tags", "mygo_drm", ".", "./ui", "./internal/drm", "./internal/text")
	cmd.Env = append(cmd.Environ(), "CGO_ENABLED=0", "GOOS=linux")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps -tags mygo_drm failed: %v\n%s", err, out)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if strings.Contains(line, "purego") {
			t.Errorf("-tags mygo_drm pulled in purego package: %s", line)
		}
	}
}
