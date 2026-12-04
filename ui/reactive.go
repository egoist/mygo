package ui

import "github.com/egoist/mygo/internal/reactive"

// Signal holds a value that the elements and memos reading it follow.
// Get reads it, and subscribes what is being bound or computed; Set
// changes it, waking what reads it, once per batch of changes.
type Signal[T any] = reactive.Signal[T]

// Memo is a value derived from signals and other memos, computed when
// read after what it read changed, and only then. What reads it follows
// it only when its value changes.
//
// A memo is also writable: Set gives it a value of its own until what it
// read changes, when it computes again. That is a value derived from
// others that the user may edit: the text of a field seeded from the
// document, or a selection that a new list resets.
type Memo[T any] = reactive.Memo[T]

// Reader is a signal or a memo.
type Reader[T any] = reactive.Reader[T]

// Selector tells many readers whether a source equals their key, waking
// only those whose answer changed: when the selection of a list moves,
// two rows change, not all of them.
type Selector[K comparable] = reactive.Selector[K]

// NewSignal returns a signal holding v. Setting an equal value (==) wakes
// nothing.
//
// Under mygo dev, a signal a view makes comes back with the value it had
// as a change of the code restarts the app, while its type and where it
// is made stay.
func NewSignal[T comparable](v T) *Signal[T] {
	s := reactive.NewSignal(v)
	if devSignal != nil {
		devSignal(s)
	}
	return s
}

// NewSignalFunc returns a signal holding v, of a type == does not compare,
// as a slice: Set wakes nothing when equal reports the values equal, and
// with a nil equal every Set wakes what reads it. Under mygo dev, it
// comes back as NewSignal's do.
func NewSignalFunc[T any](v T, equal func(a, b T) bool) *Signal[T] {
	s := reactive.NewSignalFunc(v, equal)
	if devSignal != nil {
		devSignal(s)
	}
	return s
}

// NewMemo returns a memo of fn, which lasts as long as the element or
// component making it.
func NewMemo[T comparable](fn func() T) *Memo[T] { return reactive.NewMemo(fn) }

// NewMemoFunc is NewMemo for values == does not compare.
func NewMemoFunc[T any](fn func() T, equal func(a, b T) bool) *Memo[T] {
	return reactive.NewMemoFunc(fn, equal)
}

// NewSelector returns a selector of src.
func NewSelector[K comparable](src Reader[K]) *Selector[K] { return reactive.NewSelector(src) }

// Effect runs fn now and again whenever what it read changes, for as long
// as the component making it lasts: an effect in one step, which reads
// and acts at once. Watch, which reads in one step and acts in another,
// is the effect to reach for first: what its apply reads is not followed,
// and its apply may write signals. Effect is for work that reads as it
// goes, as drawing a value to something outside the window; it may not
// write signals (in development a write there is reported), and when it
// reads an Async not ready it stops there, part done, and runs again as
// the value lands. What an element shows is bound with its properties
// instead. Made in a window, fn runs with the window's context current
// (Current).
func Effect(fn func()) {
	var e *reactive.Effect
	if c := top; c != &outside {
		e = reactive.NewEffect(func() {
			defer c.enter()()
			fn()
		})
	} else {
		e = reactive.NewEffect(fn)
	}
	if reportStatic != nil && e.Static() {
		reportStatic("an Effect")
	}
}

// reportStatic, set in development builds (the inspector) and Tester, is
// told of a Watch or Effect whose first run read no signal: it depends on
// nothing, and nothing will run it again. what names it. Bindings of
// element properties are not reported: a style that depends on a plain
// value fixed as the element is made (if header { … }) is a function of
// constants, and fine.
var reportStatic func(what string)

// Watch runs compute now and whenever what it reads changes, and apply
// with compute's value and the one before it, now and whenever the value
// changes (==): an effect in two steps, compute tracked and apply
// untracked. It is the effect to reach for first: for following a value
// with work that must not subscribe to what it reads, as writing a
// document's title to the window, scrolling to the item chosen, or
// setting a signal from another, which apply may do as a handler does
// (compute only reads). While compute reads an Async not ready, apply
// does not run: it runs once the value lands. What apply makes, as with
// Show's branches, goes before it runs again and with the component;
// compute only reads. Made in a window, both run with the window's
// context current (Current). The first apply's prev is the zero value.
func Watch[T comparable](compute func() T, apply func(v, prev T)) {
	watch(compute, apply, func(a, b T) bool { return a == b })
}

// WatchFunc is Watch for values == does not compare: apply runs when
// equal says the value changed, and with a nil equal every time compute
// runs, as for a slice changed in place.
func WatchFunc[T any](compute func() T, apply func(v, prev T), equal func(a, b T) bool) {
	watch(compute, apply, equal)
}

func watch[T any](compute func() T, apply func(v, prev T), equal func(a, b T) bool) {
	var w *reactive.Watch[T]
	if c := top; c != &outside {
		w = reactive.NewWatch(func() T {
			defer c.enter()()
			return compute()
		}, func(v, prev T) {
			defer c.enter()()
			apply(v, prev)
		}, equal)
	} else {
		w = reactive.NewWatch(compute, apply, equal)
	}
	if reportStatic != nil && w.Static() {
		reportStatic("a Watch")
	}
}

// Untrack runs fn without following what it reads.
func Untrack[T any](fn func() T) T { return reactive.Untrack(fn) }

// OnCleanup runs fn when the component, branch or row being made goes.
func OnCleanup(fn func()) { reactive.OnCleanup(fn) }

// asyncValue is an *Async as the switches over the *Value constraints
// find it, in their default case (bindAsync, asyncRead): an interface of
// methods no other type has, rather than a case of its type. A case of
// *Async[T] would keep its methods and dictionary in every app, a case of
// an interface keeps the compiler from dropping the cases a plain value
// cannot match, and an interface of Get would keep every Get method of
// the program (http.Header's, a Memo's…). A default case is linked in
// every app: it calls what is not generic, and what binds the Async is
// its method, linked only in apps that make one.
type asyncValue interface {
	// bindTo calls set, a func(T), with the value now and as it changes,
	// and reports whether set is one.
	bindTo(set any) bool
	// reader returns Get, a func() T.
	reader() any
}

// bindAsync binds v with set, a func(T), when v is an *Async of T, and
// reports whether it did.
func bindAsync(v any, set any) bool {
	a, ok := v.(asyncValue)
	return ok && a.bindTo(set)
}

// asyncRead returns how to read v, a func() T, when v is an *Async, else
// nil.
func asyncRead(v any) any {
	if a, ok := v.(asyncValue); ok {
		return a.reader()
	}
	return nil
}

// anyReader is a signal or memo of any type, as Textf's arguments.
type anyReader interface{ Any() any }

// StringValue is what a string property takes: a string, a function
// returning one, or a signal, memo or Async of one. A string makes no
// binding.
type StringValue interface {
	~string | func() string | *Signal[string] | *Memo[string] | *Async[string]
}

// BoolValue is what a bool property takes, as StringValue is.
type BoolValue interface {
	~bool | func() bool | *Signal[bool] | *Memo[bool] | *Async[bool]
}

// FloatValue is what a number property takes, as StringValue is.
type FloatValue interface {
	~float32 | ~float64 | ~int | func() float64 | *Signal[float64] | *Memo[float64] | *Async[float64]
}

// StyleValue is what Style takes: a Style, a function returning one, or a
// signal, memo or Async of one.
type StyleValue interface {
	Style | func() Style | *Signal[Style] | *Memo[Style] | *Async[Style]
}

// bindValue calls set with v's value now and whenever it changes. A plain
// value makes no binding.
func bindValue[T comparable](v any, set func(T)) {
	switch x := v.(type) {
	case func() T:
		reactive.Bind(x, set)
	case *reactive.Signal[T]:
		reactive.Bind(x.Get, set)
	case *reactive.Memo[T]:
		reactive.Bind(x.Get, set)
	case T:
		set(x)
	default:
		bindAsync(v, set)
	}
}

// follow runs fn now and whenever what it reads changes, for as long as
// the component making it lasts: a binding of a value given as a
// function, a signal or a memo, as bindValue makes, without an instance
// of reactive's generic types for the value's type, which every app
// calling a generic constructor with a constant would link (Image, Icon).
// fn reads the value tracked, and sets it untracked.
func follow(fn func()) { reactive.NewEffect(fn) }

// untracked runs fn without tracking what it reads.
func untracked(fn func()) {
	reactive.Untrack(func() struct{} { fn(); return struct{}{} })
}

// bindString binds a StringValue.
func bindString[V StringValue](v V, set func(string)) {
	switch x := any(v).(type) {
	case string:
		set(x)
	case func() string, *Signal[string], *Memo[string]:
		bindValue(x, set)
	default:
		if bindAsync(x, set) {
			return
		}
		// A named string type.
		set(anyString(x))
	}
}

// bindBool binds a BoolValue.
func bindBool[V BoolValue](v V, set func(bool)) {
	switch x := any(v).(type) {
	case bool:
		set(x)
	case func() bool, *Signal[bool], *Memo[bool]:
		bindValue(x, set)
	default:
		if bindAsync(x, set) {
			return
		}
		set(anyBool(x))
	}
}

// bindFloat binds a FloatValue.
func bindFloat[V FloatValue](v V, set func(float64)) {
	switch x := any(v).(type) {
	case float32:
		set(float64(x))
	case float64:
		set(x)
	case int:
		set(float64(x))
	case func() float64, *Signal[float64], *Memo[float64]:
		bindValue(x, set)
	default:
		if bindAsync(x, set) {
			return
		}
		set(anyFloat(x))
	}
}
