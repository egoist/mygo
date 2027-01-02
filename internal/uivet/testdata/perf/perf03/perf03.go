package perf03

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	baseCard    = s.Of(s.Padding(12), s.Radius(8))
	activeStyle = s.Of(s.Background(s.Palette.Accent))
	idleStyle   = s.Of(s.Background(s.Palette.Surface))
)

func dynBundle(on bool) s.Attr {
	if on {
		return activeStyle
	}
	return idleStyle
}

func view() {
	on := ui.NewSignal(false)
	w := ui.NewSignal(s.Px(100))
	op := ui.NewSignal[float32](1)
	bg := ui.NewSignal(s.Palette.Accent)
	attrSig := ui.NewSignal(baseCard)

	// Positive 1: style.Of with only constant attributes.
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(s.Padding(12), s.Radius(8)) // want[PERF03] 'only constant attributes.*package var'
	}))

	// Positive 2: all-constant style.Of inside a conditional branch.
	ui.Box().Style(s.Dynamic(func() s.Attr {
		if on.Get() {
			return s.Of(s.Padding(12), s.Background(s.Palette.Accent)) // want[PERF03] 'only constant attributes.*package var'
		}
		return idleStyle
	}))

	// Positive 2b: nested all-constant style.Of after dynamic bundle suggests hoisting to a package var (not .Style).
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(dynBundle(on.Get()), s.Of(s.Radius(8), s.Padding(4))) // want[PERF03] 'hoist this style.Of\(\.\.\.\) bundle to a package var$'
	}))

	// Positive 2c: all-constant style.Of after an early return is conditionally reached (must only suggest hoisting, not .Style).
	localPad := float32(6)
	ui.Box().Style(s.Dynamic(func() s.Attr {
		if on.Get() {
			return activeStyle
		}
		return s.Of(s.Padding(localPad), s.Radius(8)) // want[PERF03] 'hoist this style.Of\(\.\.\.\) bundle outside style.Dynamic$'
	}))

	// Positive 3: unconditional style.Of with hoistable static bundle before dynamic attr.
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(baseCard, s.Opacity(op.Get())) // want[PERF03] 'rebuilds constant style attribute.*baseCard'
	}))

	// Positive 4: unconditional style.Of with distinct static single-prop attr after dynamic single-prop attr.
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(s.Width(w.Get()), s.Padding(8)) // want[PERF03] 'rebuilds constant style attribute.*s.Padding\(8\)'
	}))

	// Positive 5: style.Dynamic returning a single constant attribute with no reactive reads.
	ui.Box().Style(s.Dynamic(func() s.Attr { // want[PERF03] 'constant style attribute with no reactive reads'
		return s.Padding(12)
	}))

	// Negative 1: switching pre-built package vars.
	ui.Box().Style(s.Dynamic(func() s.Attr {
		if on.Get() {
			return activeStyle
		}
		return idleStyle
	}))

	// Negative 2: all style.Of arguments are dynamic.
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(s.Width(w.Get()), s.Background(bg.Get()))
	}))

	// Negative 3: single dynamic attribute.
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.TextColor(bg.Get())
	}))

	// Negative 4: mixed style.Of inside conditional branch or after early return (cannot hoist static attr to .Style).
	ui.Box().Style(s.Dynamic(func() s.Attr {
		if on.Get() {
			return s.Of(s.Padding(12), s.Background(bg.Get()))
		}
		return s.Padding(4)
	}))
	ui.Box().Style(s.Dynamic(func() s.Attr {
		if on.Get() {
			return activeStyle
		}
		return s.Of(s.BorderWidth(1), s.Opacity(op.Get()))
	}))

	// Negative 5: static attr after opaque dynamic bundle (including nested style.Of).
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(dynBundle(on.Get()), s.Padding(8))
	}))
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(dynBundle(on.Get()), s.Of(s.Radius(8), s.Opacity(op.Get())))
	}))

	// Negative 6: overlapping style shorthands must NOT suggest hoisting later static override.
	padVal := ui.NewSignal[float32](12)
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(s.Padding(padVal.Get()), s.PaddingTop(8))
	}))
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(s.Size(w.Get(), 10), s.Width(20))
	}))
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(s.Translate(padVal.Get(), 0), s.X(5))
	}))

	// Negative 7: pointer deref, address-taken var, or slice indexing/slicing is not provably static.
	var pval float32 = 8
	ptr := &pval
	widths := []float32{10}
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(s.Width(*ptr), s.Opacity(op.Get()))
	}))
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(s.Width(pval), s.Opacity(op.Get()))
	}))
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(s.Width(widths[0]), s.Opacity(op.Get()))
	}))

	// Negative 8: passing a signal directly to style.Dynamic.
	ui.Box().Style(s.Dynamic(attrSig))
}

func main() { ui.View(view) }
