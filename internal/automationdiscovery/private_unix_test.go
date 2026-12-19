//go:build (darwin && !ios) || (linux && !android)

package automationdiscovery

import (
	"os"
	"testing"
)

func TestPrivateDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", root)
	t.Setenv("HOME", root)
	dir, err := Dir(true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Dir(false); err == nil {
		t.Fatal("accepted a directory other users can read")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Dir(true); err == nil {
		t.Fatal("accepted a symlink")
	}
}
