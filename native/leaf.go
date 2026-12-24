//go:build (darwin || linux) && !android && (arm64 || amd64)

package native

import (
	"sync"
	"unsafe"
)

// leafArgs is the most arguments callC passes: those amd64 has registers for.
const leafArgs = 6

// leafCall is a call of a C function of integers and pointers, which the
// function leaf, in assembly, makes: its result replaces the first
// argument. It is on the heap, as the function may call back into Go, which
// may then move the stack.
type leafCall struct {
	fn uintptr
	a  [leafArgs]uintptr
}

func leafAddr() uintptr

var leafFn = leafAddr()

var leafCalls = sync.Pool{New: func() any { return new(leafCall) }}

// cgocall is what cgo's calls go through, which the runtime keeps for
// packages that call C without it, purego among them.
//
//go:linkname cgocall runtime.cgocall
func cgocall(fn uintptr, arg unsafe.Pointer) int32

// callC calls fn with a. It takes about half as long as purego.SyscallN and
// allocates nothing.
func callC(fn uintptr, a [leafArgs]uintptr) uintptr {
	c := leafCalls.Get().(*leafCall)
	c.fn, c.a = fn, a
	cgocall(leafFn, unsafe.Pointer(c))
	r := c.a[0]
	leafCalls.Put(c)
	return r
}

// callbackArgs are the arguments of a call of the function callback, in
// assembly, and its result: C's memory, on its stack.
type callbackArgs struct {
	a [leafArgs]uintptr
	r uintptr
}

func callbackAddr() uintptr

func callbackGo(c *callbackArgs) { c.r = fromHost(c.a[0], c.a[1], c.a[2], c.a[3], c.a[4], c.a[5]) }

// callbackCall is callbackGo as the assembly finds it.
var callbackCall func(*callbackArgs)

// newCallback returns the C function that calls fromHost, without the
// reflection of purego's callbacks.
func newCallback() uintptr {
	callbackCall = callbackGo
	return callbackAddr()
}
