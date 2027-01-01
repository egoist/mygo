package styleattr

import "unsafe"

var controlHeightOp = Op{Name: "controlHeight", Unit: UControlHeight, Decode: func(d unsafe.Pointer, x Attr) {
	Put(d, OffControlHeight, UControlHeight, x.a != 0)
}}

// ControlHeight marks a widget's base style whose outer height follows
// Theme.ControlHeight when set. Pass false to opt a derived style (such
// as TextArea or a sub-part inside a composite control) out of it.
func ControlHeight(on bool) Attr {
	var a uint64
	if on {
		a = 1
	}
	return Attr{op: &controlHeightOp, a: a}
}
