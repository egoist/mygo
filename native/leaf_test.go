//go:build (darwin || linux) && !android && (arm64 || amd64)

package native

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

// ask asks Go the question id as an implementation does, in C: callC calls
// the callback every module has. The answer goes into the encoder's memory,
// which is on the heap: a stack may move.
func ask(id uint64, args *Encoder) reply {
	out := &args.out
	p := callC(libc.callback, [leafArgs]uintptr{kindAsk | hasOut, uintptr(id), 0, bytesPointer(args.b), uintptr(len(args.b)), uintptr(unsafe.Pointer(out))})
	runtime.KeepAlive(args)
	if p != uintptr(unsafe.Pointer(out)) {
		return readBlock(p)
	}
	b := unsafe.Slice((*byte)(unsafe.Pointer(out)), answerBytes)
	return reply{status: int64(out[0]), data: b[16 : 16+int(out[1])]}
}

func TestLeaf(t *testing.T) {
	if err := loadLibc(); err != nil {
		t.Fatal(err)
	}
	var grow func(n int) int
	grow = func(n int) int {
		var pad [256]byte
		if n == 0 {
			return int(pad[0])
		}
		return grow(n-1) + int(pad[n%256])
	}
	id := Func(func(d *Decoder, e *Encoder) error {
		n := d.Int()
		if n < 0 {
			return errors.New("negative")
		}
		// The stack moves while C is on the way back to it.
		grow(200)
		runtime.GC()
		e.String(strings.Repeat("x", int(n)))
		return nil
	}, false)
	defer Forget(id)
	for _, n := range []int{0, 1, answerBytes - 24, answerBytes - 23, 10_000} {
		args := NewEncoder()
		args.Int(int64(n))
		done := make(chan reply)
		// A new goroutine has a small stack.
		go func() { done <- ask(id, args) }()
		r := <-done
		if fits := 24+n <= answerBytes; (r.block == 0) != fits {
			t.Errorf("%d bytes: in a block %v", n, r.block != 0)
		}
		d := r.decoder()
		if s := d.String(); r.status != statusOK || len(s) != n {
			t.Errorf("%d bytes: status %d, %d bytes", n, r.status, len(s))
		}
		d.Close()
	}
	args := NewEncoder()
	args.Int(-1)
	if r := ask(id, args); r.status != statusError {
		t.Errorf("an error's status = %d", r.status)
	}
}

func TestLeafAllocs(t *testing.T) {
	if err := loadLibc(); err != nil {
		t.Fatal(err)
	}
	id := Func(func(d *Decoder, e *Encoder) error { e.Int(d.Int() + 1); return nil }, false)
	defer Forget(id)
	args := NewEncoder()
	args.Int(41)
	if n := testing.AllocsPerRun(1000, func() {
		if ask(id, args); args.out[2] != 42 {
			t.Fatalf("answer = %d", args.out[2])
		}
	}); n >= 1 && !raceEnabled {
		t.Errorf("a call and a question allocate %v times", n)
	}
}
