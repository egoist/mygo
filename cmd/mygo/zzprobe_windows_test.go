//go:build windows

package main

// A probe, not to be merged: what mygo dev's watcher sees of a directory
// that was just moved into a tree it watches, while what moved it still
// holds it.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func zzEnv(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return n
	}
	return def
}

// zzHold opens path as MoveFileEx opens what it moves: to delete it,
// sharing everything. With exclusive it shares nothing instead.
func zzHold(path string, exclusive bool) (syscall.Handle, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	const del = 0x00010000 // DELETE
	share := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE)
	if exclusive {
		share = 0
	}
	return syscall.CreateFile(p, del|syscall.SYNCHRONIZE, share, nil, syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

func zzErr(err error) string {
	if err == nil {
		return "ok"
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		if no, ok := pe.Err.(syscall.Errno); ok {
			return fmt.Sprintf("%s: errno %d (%v)", pe.Op, uintptr(no), no)
		}
		return pe.Op + ": " + pe.Err.Error()
	}
	return err.Error()
}

// zzStamps is a snapshot, with paths below dir and in order.
func zzStamps(dir string, s map[string]string) string {
	var lines []string
	for p, v := range s {
		lines = append(lines, zzRel(dir, p)+"="+v)
	}
	slices.Sort(lines)
	return "{" + strings.Join(lines, ", ") + "}"
}

func zzRel(dir, p string) string {
	if r, err := filepath.Rel(dir, p); err == nil {
		return filepath.ToSlash(r)
	}
	return p
}

// TestZZHeld snapshots a tree while a directory of it is held as its mover
// holds it, and counts the reports of a watcher that looks twice meanwhile.
func TestZZHeld(t *testing.T) {
	for _, what := range []string{"embedded", "native", "tree", "resources"} {
		dir := t.TempDir()
		web := filepath.Join(dir, "web")
		assets := filepath.Join(web, "assets")
		writeFiles(t, web, map[string]string{"src/app.ts": "x", "assets/new/logo.svg": "x"})
		in := map[string]*buildInputs{
			"embedded": {embedTrees: []string{web}}, "native": {natives: []string{web}},
			"tree": {trees: []string{web}}, "resources": {resources: web},
		}[what]
		free := zzStamps(dir, snapshot(in))
		h, err := zzHold(assets, false)
		if err != nil {
			t.Fatal(err)
		}
		_, e1 := os.ReadDir(assets)
		_, e2 := readDir(assets)
		held := zzStamps(dir, snapshot(in))
		syscall.CloseHandle(h)
		fmt.Printf("PROBE held directory, %s: os.ReadDir %s; readDir %s; same snapshot %v\nPROBE   free %s\nPROBE   held %s\n",
			what, zzErr(e1), zzErr(e2), free == held, free, held)
	}

	// A file held the same way, and one held by something that shares
	// nothing: is it still stamped?
	for _, exclusive := range []bool{false, true} {
		dir := t.TempDir()
		web := filepath.Join(dir, "web")
		writeFiles(t, web, map[string]string{"src/app.ts": "x"})
		in := &buildInputs{sourceDirs: []string{filepath.Join(web, "src")}, embedTrees: []string{web}}
		free := zzStamps(dir, snapshot(in))
		h, err := zzHold(filepath.Join(web, "src", "app.ts"), exclusive)
		if err != nil {
			t.Fatal(err)
		}
		_, e := os.Lstat(filepath.Join(web, "src", "app.ts"))
		held := zzStamps(dir, snapshot(in))
		syscall.CloseHandle(h)
		fmt.Printf("PROBE held file, exclusive %v: os.Lstat %s; same snapshot %v\nPROBE   free %s\nPROBE   held %s\n",
			exclusive, zzErr(e), free == held, free, held)
	}

	// The watcher, looking as watch does: two looks while the directory is
	// held, two once it is not. A look that finds nothing new reports what
	// changed before it.
	dir := t.TempDir()
	web := filepath.Join(dir, "web")
	writeFiles(t, web, map[string]string{"src/app.ts": "x"})
	w := &watcher{}
	w.set(&buildInputs{embedTrees: []string{web}})
	staged := filepath.Join(t.TempDir(), "assets")
	writeFiles(t, staged, map[string]string{"new/logo.svg": "x"})
	if err := os.Rename(staged, filepath.Join(web, "assets")); err != nil {
		t.Fatal(err)
	}
	h, err := zzHold(filepath.Join(web, "assets"), false)
	if err != nil {
		t.Fatal(err)
	}
	reports := 0
	look := func(when string) {
		w.mu.Lock()
		defer w.mu.Unlock()
		moved := w.look()
		var paths []string
		for _, p := range w.changed {
			paths = append(paths, zzRel(dir, p))
		}
		slices.Sort(paths)
		paths = slices.Compact(paths)
		if !moved && len(w.changed) > 0 {
			reports++
			w.changed = nil
			fmt.Printf("PROBE look %s: nothing new, REPORT %v\n", when, paths)
			return
		}
		fmt.Printf("PROBE look %s: changed %v, waiting %v\n", when, moved, paths)
	}
	look("1, held")
	look("2, held")
	syscall.CloseHandle(h)
	look("3, free")
	look("4, free")
	fmt.Printf("PROBE one directory moved in, held over two looks: %d reports\n", reports)
}

// TestZZRenameRace moves directories into a tree with os.Rename while
// another goroutine reads them as soon as they are there, as
// filepath.WalkDir reads them (os.ReadDir) and as the watcher's own readDir
// does: how often is it refused, and for how long?
func TestZZRenameRace(t *testing.T) {
	each := time.Duration(zzEnv("PROBE_SECONDS", 20)) * time.Second / 2
	root := t.TempDir()
	tree, stage := filepath.Join(root, "tree"), filepath.Join(root, "stage")
	for _, d := range []string{tree, stage} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	type result struct {
		refused   int           // attempts refused before the first that read it
		window    time.Duration // from the first refusal to the first read
		afterDone int           // refusals after os.Rename had returned
		errs      map[string]int
	}
	hows := []struct {
		name string
		read func(string) error
	}{
		{"os.ReadDir", func(p string) error { _, err := os.ReadDir(p); return err }},
		{"readDir", func(p string) error { _, err := readDir(p); return err }},
	}
	for hi, how := range hows {
		var n, hit, refused, afterDone int
		var longest time.Duration
		buckets := make([]int, 6) // <0.1ms <1ms <5ms <20ms <50ms more
		errs := map[string]int{}
		for end := time.Now().Add(each); time.Now().Before(end); n++ {
			name := fmt.Sprintf("d%d-%d", hi, n)
			src, dst := filepath.Join(stage, name), filepath.Join(tree, name)
			writeFiles(t, src, map[string]string{"new/logo.svg": "x"})
			var done atomic.Int64
			out := make(chan result)
			started := make(chan struct{})
			go func() {
				r := result{errs: map[string]int{}}
				var first time.Time
				close(started)
				for {
					err := how.read(dst)
					now := time.Now()
					switch {
					case err == nil:
						if r.refused > 0 {
							r.window = now.Sub(first)
						}
						out <- r
						return
					case errors.Is(err, fs.ErrNotExist):
					default:
						if r.refused == 0 {
							first = now
						}
						r.refused++
						if d := done.Load(); d != 0 && now.UnixNano() > d {
							r.afterDone++
						}
						r.errs[zzErr(err)]++
					}
				}
			}()
			<-started
			if err := os.Rename(src, dst); err != nil {
				t.Fatal(err)
			}
			done.Store(time.Now().UnixNano())
			r := <-out
			refused += r.refused
			afterDone += r.afterDone
			for e, c := range r.errs {
				errs[e] += c
			}
			if r.refused > 0 {
				hit++
				longest = max(longest, r.window)
				i := 0
				for _, lim := range []time.Duration{100 * time.Microsecond, time.Millisecond, 5 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond} {
					if r.window >= lim {
						i++
					}
				}
				buckets[i]++
			}
		}
		fmt.Printf("PROBE moves read with %s: %d moves, %d refused at first (%d attempts, %d after os.Rename returned), longest %v, lasting <0.1ms <1ms <5ms <20ms <50ms more: %v, errors %v\n",
			how.name, n, hit, refused, afterDone, longest, buckets, errs)
	}
}

type zzLog struct {
	mu    sync.Mutex
	start time.Time
	lines []string
}

func (l *zzLog) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.start, l.lines = time.Now(), nil
}

func (l *zzLog) add(format string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf("%8.1fms ", float64(time.Since(l.start).Microseconds())/1000)+fmt.Sprintf(format, a...))
}

func (l *zzLog) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return "PROBE   " + strings.Join(l.lines, "\nPROBE   ") + "\n"
}

// zzWatch is watcher.watch, saying what each look found.
func zzWatch(ctx context.Context, w *watcher, interval time.Duration, dir string, log *zzLog) <-chan []string {
	ch := make(chan []string, 1)
	go func() {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			w.mu.Lock()
			if w.inputs == nil {
				w.mu.Unlock()
				continue
			}
			before := w.last
			moved := w.look()
			if moved {
				var diff []string
				for p, v := range w.last {
					if before[p] != v {
						diff = append(diff, fmt.Sprintf("%s: %q -> %q", zzRel(dir, p), before[p], v))
					}
				}
				for p, v := range before {
					if _, ok := w.last[p]; !ok {
						diff = append(diff, fmt.Sprintf("%s: %q -> gone", zzRel(dir, p), v))
					}
				}
				slices.Sort(diff)
				log.add("look: %s", strings.Join(diff, "; "))
			}
			if moved || len(w.changed) == 0 {
				w.mu.Unlock()
				continue
			}
			changed := w.changed
			w.changed = nil
			w.mu.Unlock()
			select {
			case paths := <-ch:
				changed = append(changed, paths...)
			default:
			}
			slices.Sort(changed)
			changed = slices.Compact(changed)
			log.add("report %v", zzRels(dir, changed))
			ch <- changed
		}
	}()
	return ch
}

func zzRels(dir string, paths []string) []string {
	var out []string
	for _, p := range paths {
		out = append(out, zzRel(dir, p))
	}
	return out
}

// TestZZWatcher repeats the steps of TestWatcher around an embedded
// directory (an edited file, a file in a new subdirectory, then new inputs,
// after which nothing may be reported), and says what the watcher's looks
// found whenever something was.
func TestZZWatcher(t *testing.T) {
	workers := zzEnv("PROBE_WORKERS", 4)
	end := time.Now().Add(time.Duration(zzEnv("PROBE_SECONDS", 20)) * time.Second)
	var rounds, late, early, shown atomic.Int64
	var print sync.Mutex
	var wg sync.WaitGroup
	for k := range workers {
		dir, stage := t.TempDir(), t.TempDir()
		wg.Go(func() {
			log := &zzLog{start: time.Now()}
			seq := 0
			put := func(name, content string) error {
				path := filepath.Join(dir, filepath.FromSlash(name))
				top := path
				for p := filepath.Dir(path); !fileExists(p); p = filepath.Dir(p) {
					top = p
				}
				seq++
				staged := filepath.Join(stage, strconv.Itoa(seq), filepath.Base(top))
				file := filepath.Join(staged, strings.TrimPrefix(path, top))
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
					return err
				}
				log.add("put %s: moving", name)
				err := os.Rename(staged, top)
				log.add("put %s: moved", name)
				return err
			}
			fail := func(err error) {
				print.Lock()
				defer print.Unlock()
				fmt.Printf("PROBE worker %d stops: %v\n", k, err)
			}
			if err := errors.Join(put("main.go", "package main"), put("web/src/app.ts", "x")); err != nil {
				fail(err)
				return
			}
			w := &watcher{}
			w.set(&buildInputs{sourceDirs: []string{dir}})
			changes := zzWatch(t.Context(), w, 20*time.Millisecond, dir, log)
			quiet := func() []string {
				select {
				case r := <-changes:
					return r
				case <-time.After(300 * time.Millisecond):
					return nil
				}
			}
			next := func() ([]string, error) {
				select {
				case r := <-changes:
					return r, nil
				case <-time.After(time.Minute):
					return nil, errors.New("no change reported in a minute")
				}
			}
			show := func(what string, reports ...[]string) {
				if shown.Add(1) > 25 {
					return
				}
				print.Lock()
				defer print.Unlock()
				fmt.Printf("PROBE worker %d: %s", k, what)
				for _, r := range reports {
					fmt.Printf(" %v", zzRels(dir, r))
				}
				fmt.Printf("\n%s", log.text())
			}
			for i := 0; time.Now().Before(end); i++ {
				log.reset()
				w.set(&buildInputs{sourceDirs: []string{dir}, embedTrees: []string{filepath.Join(dir, "web")}})
				log.add("set: embedded directory")
				if r := quiet(); r != nil {
					early.Add(1)
					show("reported before any edit:", r)
				}
				if err := put("web/src/app.ts", []string{"y", "x"}[i%2]); err != nil {
					fail(err)
					return
				}
				r1, err := next()
				if err != nil {
					fail(err)
					return
				}
				assets := fmt.Sprintf("web/assets%d", i)
				if err := put(assets+"/new/logo.svg", "x"); err != nil {
					fail(err)
					return
				}
				r2, err := next()
				if err != nil {
					fail(err)
					return
				}
				w.set(&buildInputs{sourceDirs: []string{dir}})
				w.mu.Lock()
				log.add("set: sources alone, waiting %v", zzRels(dir, w.changed))
				w.mu.Unlock()
				if r := quiet(); r != nil {
					late.Add(1)
					show("reported after new inputs:", r1, r2, r)
				}
				rounds.Add(1)
				// Not watched now: the tree stays small.
				os.RemoveAll(filepath.Join(dir, filepath.FromSlash(assets)))
			}
		})
	}
	wg.Wait()
	fmt.Printf("PROBE watcher: %d rounds, %d with a change reported after new inputs, %d with one before any edit\n",
		rounds.Load(), late.Load(), early.Load())
}
