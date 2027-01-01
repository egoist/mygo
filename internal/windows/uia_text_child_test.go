//go:build windows && (amd64 || arm64)

package windows

import (
	"runtime"
	"slices"
	"syscall"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

func TestUIATextChildRanges(t *testing.T) {
	tree := newTestTree(t, false)
	tree.update(&platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleTextField, Value: "😀 milk\ntea"},
		{ID: 2, Parent: 0, Role: platform.RoleCheckBox, Label: "milk", HasTextRange: true, TextStart: 2, TextEnd: 6},
		{ID: 3, Parent: 0, Role: platform.RoleCheckBox, Label: "tea", HasTextRange: true, TextStart: 7, TextEnd: 10},
	}})
	field, milk, tea := tree.nodes[1], tree.nodes[2], tree.nodes[3]
	var result uintptr
	hr, _, _ := syscall.SyscallN(uiaVtbls[ifaceText][5], field.ptr(ifaceText), milk.ptr(ifaceSimple), uintptr(unsafe.Pointer(&result)))
	if uint32(hr) != uint32(sOK) || result == 0 {
		t.Fatalf("RangeFromChild: hr=%x range=%x", hr, result)
	}
	r := rangeOf(result)
	if r.start != 2 || r.end != 6 || r.e != field {
		t.Fatalf("RangeFromChild: %+v", r)
	}
	r.release()

	full := newTextRange(field, 0, 10)
	defer full.release()
	inside := newTextRange(field, 3, 5)
	defer inside.release()
	partial := newTextRange(field, 3, 8)
	defer partial.release()
	if got := full.children(); len(got) != 2 || got[0] != milk || got[1] != tea {
		t.Fatalf("whole range children: %v", got)
	}
	if got := inside.enclosing(); got != milk {
		t.Fatalf("inside range enclosing: %v", got)
	}
	if got := partial.children(); !slices.Equal(got, []*uiaElement{milk, tea}) || partial.enclosing() != field {
		t.Fatalf("partial range: children %v, enclosing %v", got, partial.enclosing())
	}

	var enclosing uintptr
	hr, _, _ = syscall.SyscallN(textRangeVtbl[11], inside.ptr(), uintptr(unsafe.Pointer(&enclosing)))
	if uint32(hr) != uint32(sOK) || enclosing != milk.ptr(ifaceSimple) {
		t.Fatalf("GetEnclosingElement: hr=%x element=%x", hr, enclosing)
	}
	milk.release()
	var array uintptr
	hr, _, _ = syscall.SyscallN(textRangeVtbl[20], full.ptr(), uintptr(unsafe.Pointer(&array)))
	if uint32(hr) != uint32(sOK) || array == 0 {
		t.Fatalf("GetChildren: hr=%x array=%x", hr, array)
	}
	var upper int32
	if h, _, _ := procSafeArrayGetUBound.Call(array, 1, uintptr(unsafe.Pointer(&upper))); h != 0 || upper != 1 {
		t.Errorf("GetChildren upper bound: hr=%x bound=%d", h, upper)
	}
	oleaut32.NewProc("SafeArrayDestroy").Call(array)

	result = 1
	hr, _, _ = syscall.SyscallN(uiaVtbls[ifaceText][5], field.ptr(ifaceText), field.ptr(ifaceSimple), uintptr(unsafe.Pointer(&result)))
	if uint32(hr) != uint32(eInvalidArg) || result != 0 {
		t.Fatalf("invalid child: hr=%x range=%x", hr, result)
	}

	milk.addRef()
	tree.update(&platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleTextField, Value: "tea"},
	}})
	result = 1
	hr, _, _ = syscall.SyscallN(uiaVtbls[ifaceText][5], field.ptr(ifaceText), milk.ptr(ifaceSimple), uintptr(unsafe.Pointer(&result)))
	if uint32(hr) != uint32(eInvalidArg) || result != 0 {
		t.Fatalf("removed child: hr=%x range=%x", hr, result)
	}
	milk.release()
}

func TestUIATextChildrenRanges(t *testing.T) {
	tree := newTestTree(t, false)
	tree.update(&platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleTextField, Value: "aa\nbb\n"},
		{ID: 3, Parent: 0, Role: platform.RoleCheckBox, HasTextRange: true, TextStart: 3, TextEnd: 5},
		{ID: 2, Parent: 0, Role: platform.RoleCheckBox, HasTextRange: true, TextStart: 0, TextEnd: 2},
		{ID: 4, Parent: 0, Role: platform.RoleCheckBox, HasTextRange: true, TextStart: 6, TextEnd: 6},
	}})
	field := tree.nodes[1]
	for _, tc := range []struct {
		name        string
		start, end  int
		enclosingID uint64
		children    []uint64
	}{
		{"whole document", 0, 6, 1, []uint64{2, 3, 4}},
		{"part of two tasks", 1, 4, 1, []uint64{2, 3}},
		{"line break", 2, 3, 1, nil},
		{"one task", 0, 2, 2, nil},
		{"caret inside task", 1, 1, 2, nil},
		{"empty task", 6, 6, 4, nil},
		{"last task and empty task", 3, 6, 1, []uint64{3, 4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newTextRange(field, tc.start, tc.end)
			defer r.release()
			if got := r.enclosing().n.ID; got != tc.enclosingID {
				t.Fatalf("enclosing element = %d, want %d", got, tc.enclosingID)
			}
			if got := ids(r.children()); !slices.Equal(got, tc.children) {
				t.Fatalf("children = %v, want %v", got, tc.children)
			}
			array := new(uintptr)
			var pin runtime.Pinner
			pin.Pin(array)
			defer pin.Unpin()
			hr, _, _ := syscall.SyscallN(textRangeVtbl[20], r.ptr(), uintptr(unsafe.Pointer(array)))
			if uint32(hr) != uint32(sOK) || *array == 0 {
				t.Fatalf("GetChildren: hr=%x array=%x", hr, *array)
			}
			defer oleaut32.NewProc("SafeArrayDestroy").Call(*array)
			var upper int32
			if h, _, _ := procSafeArrayGetUBound.Call(*array, 1, uintptr(unsafe.Pointer(&upper))); h != 0 || upper != int32(len(tc.children)-1) {
				t.Fatalf("GetChildren upper bound: hr=%x bound=%d, want %d", h, upper, len(tc.children)-1)
			}
		})
	}
}

func TestUIAExpandEmptyFinalTask(t *testing.T) {
	tree := newTestTree(t, false)
	tree.update(&platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleTextField, Value: "aa\nbb\n"},
		{ID: 2, Parent: 0, Role: platform.RoleCheckBox, HasTextRange: true, TextStart: 3, TextEnd: 5},
		{ID: 3, Parent: 0, Role: platform.RoleCheckBox, HasTextRange: true, TextStart: 6, TextEnd: 6},
	}})
	for _, unit := range []int{unitLine, unitParagraph} {
		r := newTextRange(tree.nodes[1], 6, 6)
		hr, _, _ := syscall.SyscallN(textRangeVtbl[6], r.ptr(), uintptr(unit))
		if uint32(hr) != uint32(sOK) || r.start != 6 || r.end != 6 || r.enclosing() != tree.nodes[3] {
			t.Errorf("unit %d: hr=%x range=%d-%d enclosing=%d, want empty final task", unit, hr, r.start, r.end, r.enclosing().n.ID)
		}
		r.release()
	}
	tree.update(&platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleTextField, Value: "aa\nbb"},
	}})
	r := newTextRange(tree.nodes[1], 5, 5)
	defer r.release()
	r.expand(unitLine)
	if r.start != 3 || r.end != 5 {
		t.Errorf("nonempty final line: range=%d-%d, want 3-5", r.start, r.end)
	}
}

func TestUIAToggleReadOnly(t *testing.T) {
	tree := newTestTree(t, false)
	handler := &recordingWindowHandler{}
	tree.s = &surface{w: &window{h: handler}}
	tree.update(&platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleCheckBox, States: platform.AccessReadOnly, Actions: platform.ActionPress},
		{ID: 2, Parent: -1, Role: platform.RoleCheckBox, States: platform.AccessReadOnly, HasTextRange: true},
		{ID: 3, Parent: -1, Role: platform.RoleCheckBox, Actions: platform.ActionPress},
	}})
	for _, tc := range []struct {
		id   uint64
		want uintptr
		sent bool
	}{
		{1, sOK, true},
		{2, uiaInvalidOperation, false},
		{3, sOK, true},
	} {
		handler.events = nil
		e := tree.nodes[tc.id]
		hr, _, _ := syscall.SyscallN(uiaVtbls[ifaceToggle][3], e.ptr(ifaceToggle))
		if uint32(hr) != uint32(tc.want) {
			t.Errorf("toggle %d: hr=%x, want %x", tc.id, hr, tc.want)
		}
		if tc.sent {
			if len(handler.events) != 1 || handler.events[0].ID != tc.id || handler.events[0].Action != platform.AccessPress {
				t.Errorf("toggle %d: events = %+v", tc.id, handler.events)
			}
		} else if len(handler.events) != 0 {
			t.Errorf("toggle %d: unexpected events = %+v", tc.id, handler.events)
		}
	}
}
