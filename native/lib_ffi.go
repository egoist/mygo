//go:build (darwin || linux || windows) && !android

package native

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ffi"
	"github.com/egoist/mygo/internal/nativelib"
)

// lastModule numbers the modules as they load.
var lastModule atomic.Uint64

// library is the loaded implementation of a module: a native library,
// found and loaded as package ffi finds and loads any (see ffi.Library.Path).
type library struct {
	lib   *ffi.Library
	syms  sync.Map // name → uintptr
	boxes sync.Map // interface → uintptr, 0 for none
}

var libc struct {
	once     sync.Once
	malloc   uintptr
	free     uintptr
	isMain   uintptr
	callback uintptr
	err      error
}

func loadLibc() error {
	libc.once.Do(func() {
		if libc.malloc, libc.free, libc.isMain, libc.err = openLibc(); libc.err != nil {
			return
		}
		// One callback for every module, created once.
		libc.callback = newCallback()
	})
	return libc.err
}

func isMainThread() bool {
	if loadLibc() != nil {
		return false
	}
	return mainThread()
}

// answerBytes is the size of the memory a caller gives for an answer, on
// both sides: a larger one comes in a block.
const answerBytes = 512

// answerMemory is where the implementation may write the answer of a call,
// as a block.
type answerMemory [answerBytes / 8]uint64

// hasOut is set in the kind of what the implementation tells Go when it
// gives answerBytes of memory for the answer.
const hasOut = 1 << 16

// fromHost is what the implementation tells Go: the callback every module
// shares. It returns the answer of a question, a block: out, where the
// implementation gave that and it fits.
func fromHost(kind, id, status, data, n, out uintptr) uintptr {
	k := uint64(kind &^ hasOut)
	in := bytesOf(data, int(n))
	if n > 0 && k != kindAsk && k != kindInvoke {
		// Read once this returned.
		in = append([]byte(nil), in...)
	}
	st, e, ok := handle(k, uint64(id), int64(status), in)
	if !ok {
		return 0
	}
	if kind&hasOut != 0 && 16+len(e.bytes()) <= answerBytes {
		writeBlock(out, st, e.bytes())
	} else {
		out = newBlock(st, e.bytes())
	}
	e.release()
	return out
}

// newBlock copies a result into memory the platform frees: its status, its
// length, then its bytes.
func newBlock(status int64, data []byte) uintptr {
	p := callC(libc.malloc, [leafArgs]uintptr{uintptr(16 + len(data))})
	if p == 0 {
		return 0
	}
	writeBlock(p, status, data)
	return p
}

func writeBlock(p uintptr, status int64, data []byte) {
	b := unsafe.Slice(bytesAt(p), 16+len(data))
	binary.LittleEndian.PutUint64(b, uint64(status))
	binary.LittleEndian.PutUint64(b[8:], uint64(len(data)))
	copy(b[16:], data)
}

// readBlock reads a block the platform made, which the reply frees.
func readBlock(p uintptr) reply {
	if p == 0 {
		return reply{}
	}
	head := unsafe.Slice(bytesAt(p), 16)
	n := binary.LittleEndian.Uint64(head[8:])
	return reply{status: int64(binary.LittleEndian.Uint64(head)), data: bytesOf(p+16, int(n)), block: p}
}

func freeBlock(p uintptr) { callC(libc.free, [leafArgs]uintptr{p}) }

func (m *Module) load() (*library, error) {
	if !m.loaded.Load() {
		m.loadOnce()
	}
	return m.lib, m.err
}

// loadOnce opens the module, once. On Linux, Swift takes the thread that
// loads it for the main actor's, and ends the process when a method of the
// main thread runs on another. A module in Swift alone opens on the main
// thread there, which must not be waiting for the caller, as for a method of
// the main thread. Before App.Run or after the app quit, it opens on the
// caller's.
func (m *Module) loadOnce() {
	open := func() {
		// The modules it uses first, and neither these nor the wait for the
		// main thread inside once: that thread may be loading the module too.
		for _, name := range m.Deps {
			if dep := registered(name); dep != nil {
				dep.load()
			}
		}
		m.once.Do(func() { m.lib, m.err = m.open() })
		m.loaded.Store(true)
	}
	if runtime.GOOS != "linux" || !m.onlySwift() || mygo.App.IsPackaged() || onMain(MainThread, open) != nil {
		open()
	}
}

// onlySwift reports whether the module has no Rust or Zig, which Linux runs
// rather than its Swift.
func (m *Module) onlySwift() bool {
	return slices.Contains(m.Langs, "swift") && !slices.Contains(m.Langs, "rust") && !slices.Contains(m.Langs, "zig")
}

func (m *Module) open() (*library, error) {
	min := m.MinMacOS
	if runtime.GOOS == "ios" {
		min = m.MinIOS
	}
	if !m.supported() || min != "" && olderMacOS(min) {
		return nil, errors.ErrUnsupported
	}
	if err := loadLibc(); err != nil {
		return nil, err
	}
	// The modules it uses first, whose libraries it links to: dyld then
	// finds them loaded, by their install names, wherever they are.
	for _, name := range m.Deps {
		dep := registered(name)
		if dep == nil {
			return nil, fmt.Errorf("native: %s uses the native module %s, which the program does not link", m.Name, name)
		}
		if _, err := dep.load(); err != nil {
			return nil, err
		}
	}
	fl := ffi.New(m.Name, m.published()).From(m.Dir)
	if err := m.checkFresh(fl); err != nil {
		return nil, err
	}
	if err := fl.Load(); err != nil {
		return nil, fmt.Errorf("native: %w", err)
	}
	lib := &library{lib: fl}
	init, err := lib.sym(m, "init")
	if err != nil {
		return nil, err
	}
	// The module's index makes its continuations' ids unique.
	idx := lastModule.Add(1)
	modules.Store(idx, m)
	// The implementation allocates the blocks it gives Go, and frees those
	// Go gives it, with the C library's malloc and free, as Go does.
	purego.SyscallN(init, libc.callback, uintptr(idx<<contBits), libc.malloc, libc.free)
	return lib, nil
}

// LibraryName is the file of a module's implementation on this system.
func LibraryName(module string) string { return nativelib.FileName(module, runtime.GOOS) }

// published returns the manifest of a module that a dependency of the
// program declares, in the module cache, where the files it publishes are
// built from the sources there: go run and go test then download its
// library, as the CLI does. A module of the program's own is built from its
// sources instead, which may have changed since they were published.
func (m *Module) published() []byte {
	if m.Dir == "" || mygo.App.IsPackaged() || !inModuleCache(m.Dir) {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(m.Dir, nativelib.ManifestFile))
	if err != nil {
		return nil
	}
	if man, err := nativelib.Parse(data); err != nil {
		return nil
	} else if _, ok := man.Lookup(m.Name); !ok {
		return nil
	}
	return data
}

// inModuleCache reports whether dir is in Go's module cache, whose
// directories are named module@version.
func inModuleCache(dir string) bool {
	for e := range strings.SplitSeq(filepath.ToSlash(dir), "/") {
		if i := strings.LastIndex(e, "@v"); i > 0 && i+2 < len(e) && e[i+2] >= '0' && e[i+2] <= '9' {
			return true
		}
	}
	return false
}

// checkFresh refuses a build of the implementation that mygo dev or
// mygo native build -target host made for go test and go run, in the module's .mygo/native, once the
// Swift sources are newer: the build would not be what they say.
func (m *Module) checkFresh(l *ffi.Library) error {
	if m.Dir == "" || mygo.App.IsPackaged() {
		return nil
	}
	path, err := l.Path()
	if err != nil {
		return fmt.Errorf("native: the implementation of %s is not built: run mygo dev, or mygo native build -target host %s (%w)", m.Name, m.Dir, err)
	}
	if !strings.Contains(filepath.ToSlash(path), "/.mygo/native/") {
		return nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	var newer time.Time
	for _, lang := range m.Langs {
		if t := newestSource(filepath.Join(m.Dir, lang)); t.After(newer) {
			newer = t
		}
	}
	if newer.After(st.ModTime()) {
		return fmt.Errorf("native: the implementation of %s is older than its sources: run mygo dev, or mygo native build -target host %s", m.Name, m.Dir)
	}
	return nil
}

// newestSource returns when a source of the implementation in dir last
// changed: its Swift, Rust or Zig, or what builds it.
func newestSource(dir string) time.Time {
	var t time.Time
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if (strings.HasPrefix(d.Name(), ".") || d.Name() == "target" || d.Name() == "zig-out") && path != dir {
				return filepath.SkipDir
			}
			return nil
		}
		if ext := filepath.Ext(path); ext == ".swift" || ext == ".rs" || ext == ".zig" || ext == ".toml" || ext == ".zon" {
			if info, err := d.Info(); err == nil && info.ModTime().After(t) {
				t = info.ModTime()
			}
		}
		return nil
	})
	return t
}

func (l *library) sym(m *Module, name string) (uintptr, error) {
	if p, ok := l.syms.Load(name); ok {
		return p.(uintptr), nil
	}
	full := "mygo_" + m.Symbol + "_" + name
	p, err := l.lib.Symbol(full)
	if err != nil {
		return 0, fmt.Errorf("native: %s has no %s: rebuild it: run mygo dev, or mygo native build -target host %s", LibraryName(m.Name), full, m.Dir)
	}
	l.syms.Store(name, p)
	return p, nil
}

// box returns a box of the object h as the interface iface, which takes over
// its reference: a call then reads the object from it, where finding the
// interface of an object takes Swift longer than the rest of a small call.
// It returns h where the implementation makes none: in other languages, and
// for interfaces of the main thread's (nativegen's swiftGen.box).
func (l *library) box(m *Module, iface string, h uint64) uint64 {
	fn, ok := l.boxes.Load(iface)
	if !ok {
		// None is no error, so not looked for again.
		p, _ := l.lib.Symbol("mygo_" + m.Symbol + "_box_" + iface)
		fn, _ = l.boxes.LoadOrStore(iface, p)
	}
	if fn.(uintptr) == 0 {
		return h
	}
	return uint64(callC(fn.(uintptr), [leafArgs]uintptr{uintptr(h)}))
}

// invoke calls the function name on the object h, with the arguments args,
// which it releases or the reply holds. The implementation writes an answer
// that fits into args' memory, and returns its address.
func (l *library) invoke(m *Module, name string, h uint64, args *Encoder, call uint64) reply {
	fn, err := l.sym(m, name)
	if err != nil {
		args.release()
		return reply{status: statusError, data: errorBlock(err)}
	}
	if args == nil {
		args = NewEncoder()
	}
	out := uintptr(unsafe.Pointer(&args.out))
	p := callC(fn, [leafArgs]uintptr{uintptr(h), bytesPointer(args.b), uintptr(len(args.b)), uintptr(call), out, answerBytes})
	if p == out {
		b := unsafe.Slice((*byte)(unsafe.Pointer(&args.out)), answerBytes)
		return reply{status: int64(args.out[0]), data: b[16 : 16+int(args.out[1])], enc: args}
	}
	args.release()
	if p == 0 {
		return reply{status: statusOK}
	}
	return readBlock(p)
}

func (l *library) simple(m *Module, name string, a, b uintptr) {
	if fn, err := l.sym(m, name); err == nil {
		callC(fn, [leafArgs]uintptr{a, b})
	}
}

func (l *library) release(m *Module, h uint64)   { l.simple(m, "release", uintptr(h), 0) }
func (l *library) cancel(m *Module, call uint64) { l.simple(m, "cancel", uintptr(call), 0) }
func (l *library) next(m *Module, call uint64)   { l.simple(m, "next", uintptr(call), 0) }

// resume answers a continuation with a block the platform frees.
func (l *library) resume(m *Module, cont uint64, status int64, data []byte) {
	l.simple(m, "resume", uintptr(cont), newBlock(status, data))
}

// directSym calls the C function of a method of numbers, by its name.
func (l *library) directSym(m *Module, name string, h uint64, args []uintptr) uintptr {
	fn, err := l.sym(m, name)
	if err != nil {
		return 0
	}
	return l.direct(fn, h, args)
}

// direct calls fn, a method of numbers, on the object h.
func (l *library) direct(fn uintptr, h uint64, args []uintptr) uintptr {
	if len(args) < leafArgs {
		var a [leafArgs]uintptr
		a[0] = uintptr(h)
		copy(a[1:], args)
		return callC(fn, a)
	}
	// SyscallN's arguments escape, whatever their size: the fewer, the
	// less it allocates.
	a := make([]uintptr, 1+len(args))
	a[0] = uintptr(h)
	copy(a[1:], args)
	r, _, _ := purego.SyscallN(fn, a...)
	return r
}

func allocate(n int) uintptr {
	if loadLibc() != nil {
		return 0
	}
	return callC(libc.malloc, [leafArgs]uintptr{uintptr(max(n, 1))})
}

func deallocate(p uintptr) { callC(libc.free, [leafArgs]uintptr{p}) }
