//go:build !js

package mygo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadDirBounded(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"b", "a", ".a.old-1", "c"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := readDirBounded(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	want := []string{".a.old-1", "a", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if _, err := readDirBounded(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("a missing folder read without an error")
	}
}
