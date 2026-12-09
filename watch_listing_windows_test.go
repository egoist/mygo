package mygo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

// fileWatchTestScan starts a scan of dir with the fake backend taking
// Subtree targets, as Windows does.
func fileWatchTestScan(tb testing.TB, dir string) *fileWatchScan {
	tb.Helper()
	fb.FileWatchSubtree = true
	tb.Cleanup(func() { fb.FileWatchSubtree = false })
	native, err := backend().NewFileWatch(func(platform.FileWatchNotice) {})
	if err != nil {
		tb.Fatal(err)
	}
	w := &FileWatcher{ctx: context.Background(), root: dir, native: native, opts: FileWatchOptions{Recursive: true, MaxEntries: 1 << 20}}
	s := newFileWatchScan(w)
	if _, err := s.start(); err != nil {
		tb.Fatal(err)
	}
	if !s.subtree {
		tb.Fatal("the scan's root has no subtree target")
	}
	tb.Cleanup(func() { s.close(); native.Close() })
	return s
}

func fileWatchSorted(events []FileEvent) []string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = fmt.Sprintf("%+v", e)
	}
	slices.Sort(out)
	return out
}

// A listing after a notice, which takes what reading the directory says
// of files it knows, reports what looking at everything again reports.
func TestFileWatchListingMatchesRescan(t *testing.T) {
	dir := t.TempDir()
	stamp := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	write := func(name, content string, keep bool) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(name))
		var old os.FileInfo
		if keep {
			var err error
			if old, err = os.Stat(p); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		at := stamp
		if keep {
			at = old.ModTime()
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b", "c", "d", "sub/x", "sub/y"} {
		write(name, "abc", false)
	}
	listed := fileWatchTestScan(t, dir)
	rescanned := fileWatchTestScan(t, dir)
	step := func(name string, change func()) {
		t.Helper()
		change()
		listed.lists["."] = true
		listed.lists["sub"] = true
		rescanned.all = true
		a, err := listed.update()
		if err != nil {
			t.Fatal(err)
		}
		b, err := rescanned.update()
		if err != nil {
			t.Fatal(err)
		}
		if got, want := fileWatchSorted(a), fileWatchSorted(b); !slices.Equal(got, want) {
			t.Errorf("%s: listing reported %v, looking at everything %v", name, got, want)
		} else {
			t.Logf("%s: %v", name, got)
		}
		if !maps_equal(listed.entries, rescanned.entries) {
			t.Errorf("%s: the scans keep different entries", name)
		}
	}
	rename := func(from, to string) {
		t.Helper()
		if err := os.Rename(filepath.Join(dir, filepath.FromSlash(from)), filepath.Join(dir, filepath.FromSlash(to))); err != nil {
			t.Fatal(err)
		}
	}
	step("same size and time, new content", func() { write("a", "xyz", true) })
	step("same size, new time", func() { write("a", "def", false); write("a", "ghi", false) })
	step("new size", func() { write("b", "abcd", false) })
	step("renamed", func() { rename("b", "e") })
	step("replaced by a file of the same size and time", func() {
		write("tmp", "abc", false)
		rename("tmp", "c")
	})
	step("swapped names", func() {
		write("d", "abc", false)
		write("e", "abc", false)
		rename("d", "tmp")
		rename("e", "d")
		rename("tmp", "e")
	})
	step("removed", func() {
		if err := os.Remove(filepath.Join(dir, "a")); err != nil {
			t.Fatal(err)
		}
	})
	step("recreated with the same name, size and time", func() {
		write("a", "abc", false)
	})
	step("directory recreated with the same files", func() {
		if err := os.RemoveAll(filepath.Join(dir, "sub")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "sub"), 0700); err != nil {
			t.Fatal(err)
		}
		write("sub/x", "abc", false)
		write("sub/y", "abc", false)
	})
	step("read-only", func() {
		if err := os.Chmod(filepath.Join(dir, "c"), 0400); err != nil {
			t.Fatal(err)
		}
	})
	step("file replaced by a directory", func() {
		if err := os.Remove(filepath.Join(dir, "sub", "y")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "sub", "y"), 0700); err != nil {
			t.Fatal(err)
		}
	})
	os.Chmod(filepath.Join(dir, "c"), 0600)
}

func maps_equal(a, b map[string]fileWatchEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w.id != v.id || w.size != v.size || w.mtime != v.mtime || w.mode != v.mode {
			return false
		}
	}
	return true
}

// TestFileWatchListingStaleEntries logs what reading a directory says of a
// file written through a handle still open, and of a hard link written
// through its other name, next to what a stat says.
func TestFileWatchListingStaleEntries(t *testing.T) {
	dir := t.TempDir()
	read := func(name string) (listed, statted os.FileInfo) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() == name {
				listed, _ = e.Info()
			}
		}
		statted, err = os.Lstat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	f, err := os.Create(filepath.Join(dir, "open"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.WriteString("abc")
	l, s := read("open")
	t.Logf("open handle after write: listing size %d time %v; stat size %d time %v", l.Size(), l.ModTime(), s.Size(), s.ModTime())
	f.WriteString(strings.Repeat("x", 1<<20))
	l, s = read("open")
	t.Logf("open handle after 1 MB more: listing size %d time %v; stat size %d time %v", l.Size(), l.ModTime(), s.Size(), s.ModTime())
	l, _ = read("open")
	t.Logf("listing again after the stat: size %d", l.Size())

	if err := os.WriteFile(filepath.Join(dir, "link1"), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(dir, "link1"), filepath.Join(dir, "link2")); err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "link1"), []byte("abcdef"), 0600); err != nil {
		t.Fatal(err)
	}
	l, s = read("link2")
	t.Logf("hard link written through its other name: listing size %d; stat size %d", l.Size(), s.Size())
}

// BenchmarkFileWatchListing times what a Windows watch does after a file
// is created and then removed in a directory of n others: list it again.
func BenchmarkFileWatchListing(b *testing.B) {
	for _, n := range []int{100, 1000, 5000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			dir := b.TempDir()
			for i := range n {
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprint("f", i)), []byte("content"), 0600); err != nil {
					b.Fatal(err)
				}
			}
			root, err := filepath.EvalSymlinks(dir)
			if err != nil {
				b.Fatal(err)
			}
			s := fileWatchTestScan(b, root)
			p := filepath.Join(root, "new")
			b.ReportAllocs()
			for b.Loop() {
				if err := os.WriteFile(p, nil, 0600); err != nil {
					b.Fatal(err)
				}
				s.lists["."] = true
				if events, err := s.update(); err != nil || len(events) != 1 {
					b.Fatal(events, err)
				}
				if err := os.Remove(p); err != nil {
					b.Fatal(err)
				}
				s.lists["."] = true
				if events, err := s.update(); err != nil || len(events) != 1 {
					b.Fatal(events, err)
				}
			}
		})
	}
}
