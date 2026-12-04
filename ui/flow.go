package ui

import (
	"reflect"

	"github.com/egoist/mygo/internal/reactive"
)

// group makes a group node: what Show, For and Dynamic make goes in it,
// laid out in its place in its parent.
func (c *Context) group() nodeID { return c.add(kindGroup).id }

// clearGroup removes what a group holds: at once, or, for what has an
// Exit, once it went there.
func (e *engine) clearGroup(id nodeID) {
	for k := e.n(id).first; k != 0; {
		next := e.n(k).next
		if e.n(k).flags&flagExiting == 0 {
			e.depart(k)
		}
		k = next
	}
}

// depart takes id out of the view: at once, or, where it has an Exit,
// once it went there, and reports whether it stays as it leaves.
func (e *engine) depart(id nodeID) bool {
	if e.motion != nil {
		return e.motion.leave(e, id)
	}
	e.remove(id)
	return false
}

// nextLive returns the sibling after id that is not leaving.
func (e *engine) nextLive(id nodeID) nodeID {
	c := e.n(id).next
	for c != 0 && e.n(c).flags&flagExiting != 0 {
		c = e.n(c).next
	}
	return c
}

// boolReader returns a function reading a BoolValue, and whether it
// changes at all.
func boolReader[V BoolValue](v V) (func() bool, bool) {
	switch x := any(v).(type) {
	case bool:
		return func() bool { return x }, false
	case func() bool:
		m := reactive.NewMemo(x)
		return m.Get, true
	case *Signal[bool]:
		return x.Get, true
	case *Memo[bool]:
		return x.Get, true
	}
	if get, ok := asyncRead(v).(func() bool); ok {
		return get, true
	}
	b := anyBool(v)
	return func() bool { return b }, false
}

// Show makes the elements then makes while cond is true, and those of
// otherwise, if given, while it is false. When cond changes, what the
// other branch made goes, and the branch's elements are made anew.
func Show[V BoolValue](cond V, then func(), otherwise ...func()) {
	c := here()
	id := c.group()
	e := c.e
	read, changes := boolReader(cond)
	build := func(on bool) {
		fn := then
		if !on {
			fn = nil
			if len(otherwise) > 0 {
				fn = otherwise[0]
			}
		}
		if fn != nil {
			c.in(id, 0, fn)
		}
	}
	if !changes {
		build(read())
		return
	}
	// apply runs as cond changes, and again after a branch panicked (an
	// Errored's reset), with the same value: either way what the group
	// holds goes, the other branch or what the one that panicked made.
	reactive.NewWatch(read, func(on, _ bool) {
		e.clearGroup(id)
		build(on)
	}, func(a, b bool) bool { return a == b })
}

// Dynamic makes elements with fn, and makes them anew whenever what fn
// read as it made them changes: for a part of a view easier written with
// plain if and for over signals than with Show and For. A run that reads
// an Async not ready, or panics, makes nothing: what the last run made
// stays until a run goes through.
//
// Every signal fn reads makes it run again, those read only to make the
// elements inside too (a window's size for an Enter pose): each change
// makes them all anew, and what showed plays its Exit. Read such values
// in bindings (Style with a func, Text with a signal), or follow only
// what decides what to show with DynamicOn.
func Dynamic(fn func()) {
	d := newDynamic(true)
	reactive.NewEffect(func() { d.run(fn) })
}

// DynamicOn makes elements with fn given what key returns, and makes them
// anew only when that changes: key is tracked, fn is not, as a view's
// body. It is Dynamic for when what fn reads to make the elements, a
// window's size for an Enter pose or a value shown once, must not remake
// them; such reads made in fn are reported as untracked in development,
// as in any body: Peek them, or bind them.
//
//	ui.DynamicOn(page.Get, func(p Page) {
//		switch p {
//		case Home:
//			homeView()
//		case Settings:
//			settingsView()
//		}
//	})
func DynamicOn[K comparable](key func() K, fn func(K)) {
	d := newDynamic(false)
	m := reactive.NewMemo(key)
	reactive.NewEffect(func() {
		k := m.Get()
		d.run(func() { fn(k) })
	})
}

// dynamic is what Dynamic and DynamicOn make into: their group, and the
// owner of what shows.
type dynamic struct {
	c       *Context
	id      nodeID
	shown   *reactive.Owner
	tracked bool
}

// newDynamic makes a Dynamic's group where the view is, tracking what its
// function reads or, for DynamicOn, not.
func newDynamic(tracked bool) *dynamic {
	c := here()
	d := &dynamic{c: c, id: c.group(), tracked: tracked}
	reactive.OnCleanup(func() {
		if d.shown != nil {
			d.shown.Dispose()
		}
	})
	return d
}

// enter runs fn in o: tracked by the effect running, for Dynamic, or as a
// view's body, for DynamicOn.
func (d *dynamic) enter(o *reactive.Owner, fn func()) {
	if d.tracked {
		o.Within(fn)
	} else {
		o.Run(fn)
	}
}

// run makes the elements with fn, in place of those shown.
func (d *dynamic) run(fn func()) {
	c, id := d.c, d.id
	e := c.e
	// Made in an owner of its own, kept only once fn ran through: the
	// first run in place, the next aside, in a group of their own,
	// while what showed stays until then.
	o := reactive.NewRoot()
	g := id
	if d.shown != nil {
		g = e.alloc(kindGroup)
		e.stats.Made-- // scaffolding, not an element
		e.insert(id, g, 0)
	}
	done := false
	defer func() {
		if !done {
			untracked(func() {
				o.Dispose()
				if g != id {
					e.remove(g)
				} else {
					for k := e.n(id).first; k != 0; {
						next := e.n(k).next
						e.remove(k)
						k = next
					}
				}
			})
		}
	}()
	if g == id {
		d.enter(o, func() { c.in(id, 0, fn) })
	} else {
		r, b := e.replacing, e.building
		e.replacing, e.building = id, g
		func() {
			defer func() { e.replacing, e.building = r, b }()
			d.enter(o, func() { c.in(g, 0, fn) })
		}()
	}
	done = true
	untracked(func() {
		if d.shown != nil {
			d.shown.Dispose()
		}
		d.shown = o
		if g == id {
			return
		}
		// What showed goes, after its Exit if it has one, and what
		// fn made takes its place.
		for k := e.n(id).first; k != 0; {
			next := e.n(k).next
			if k != g && e.n(k).flags&flagExiting == 0 {
				e.depart(k)
			}
			k = next
		}
		for k := e.n(g).first; k != 0; {
			next := e.n(k).next
			e.unlink(k)
			e.insert(id, k, 0)
			k = next
		}
		e.remove(g)
	})
}

// ListValue is what For takes: a slice, or a function, signal, memo or
// Async giving one.
type ListValue[T any] interface {
	[]T | func() []T | *Signal[[]T] | *Memo[[]T] | *Async[[]T]
}

// forRow is a row of a For: its group, its owner and the item it shows.
type forRow[T any] struct {
	group nodeID
	gen   uint32
	owner *reactive.Owner
	item  T
}

// sameItem returns how For and lists tell an item unchanged: with ==
// where T compares, and as reflect.DeepEqual where it doesn't (a struct
// holding a slice) or where an interface in it holds a value that doesn't
// (a slice in an any). Otherwise each such item would count as changed,
// and each update make every row anew.
func sameItem[T any]() func(a, b T) bool {
	if !reflect.TypeFor[T]().Comparable() {
		return func(a, b T) bool { return reflect.DeepEqual(a, b) }
	}
	return func(a, b T) (eq bool) {
		defer func() {
			if recover() != nil {
				eq = reflect.DeepEqual(a, b)
			}
		}()
		return any(a) == any(b)
	}
}

// makeRow makes r's elements with fn, in its owner. When fn panics (an
// Errored around takes it, and runs the For again), what it made goes,
// the row with it, and the panic goes on.
func makeRow[T any](e *engine, r *forRow[T], fn func()) {
	ok := false
	defer func() {
		if !ok {
			untracked(func() {
				r.owner.Dispose()
				e.remove(r.group)
			})
		}
	}()
	r.owner.Run(fn)
	ok = true
}

// For makes a row of elements for each item, with row, keyed by key: when
// the items change, the rows of the keys that stay are kept, moved where
// their items went, those of keys that went go, and rows are made for the
// new ones. A row whose item changed under the same key is made anew, as
// == tells, or reflect.DeepEqual for items == can't compare; keep
// what changes of an item in signals of its own to change only what shows
// it.
func For[T any, K comparable, V ListValue[T]](items V, key func(T) K, row func(item T)) {
	c := here()
	id := c.group()
	e := c.e
	rows := map[K]*forRow[T]{}
	// leaving are the rows whose keys went, on their way out: one comes
	// back, from where it is, if its key does.
	var leaving map[K]*forRow[T]
	same := sameItem[T]()
	reactive.OnCleanup(func() {
		for _, r := range rows {
			r.owner.Dispose()
		}
		for _, r := range leaving {
			r.owner.Dispose()
		}
	})
	seen := map[K]bool{}
	update := func(list []T) {
		clear(seen)
		// Made or kept, in order.
		order := make([]*forRow[T], 0, len(list))
		for _, item := range list {
			k := key(item)
			if seen[k] {
				continue // the first of a key wins
			}
			seen[k] = true
			r := rows[k]
			if r == nil && leaving[k] != nil {
				r = leaving[k]
				delete(leaving, k)
				g := e.n(r.group)
				if g.gen == r.gen && g.flags&(flagRemoved|flagExiting) == flagExiting && same(r.item, item) {
					// Back, from where it is.
					e.ext[r.group].owner = nil
					e.motion.revive(e, r.group)
					rows[k] = r
				} else {
					r = nil
				}
			}
			if r != nil && !same(r.item, item) {
				r.owner.Dispose()
				e.remove(r.group)
				r = nil
			}
			if r == nil {
				r = &forRow[T]{owner: reactive.NewRoot(), item: item}
				r.group = e.alloc(kindGroup)
				r.gen = e.n(r.group).gen
				e.insert(id, r.group, 0)
				e.x(r.group).key = k
				makeRow(e, r, func() { c.in(r.group, 0, func() { row(item) }) })
				rows[k] = r
			}
			order = append(order, r)
		}
		for k, r := range leaving {
			if g := e.n(r.group); g.gen != r.gen || g.flags&flagRemoved != 0 {
				delete(leaving, k)
			}
		}
		for k, r := range rows {
			if !seen[k] {
				// It goes, after its Exit if it has one: what it made
				// goes with it, unless its key comes back first.
				e.x(r.group).owner = r.owner
				if e.depart(r.group) {
					if leaving == nil {
						leaving = map[K]*forRow[T]{}
					}
					leaving[k] = r
				}
				delete(rows, k)
			}
		}
		// Into place from the end, so that rows already in place stay;
		// rows leaving stay where they are among them.
		var before nodeID
		for i := len(order) - 1; i >= 0; i-- {
			g := order[i].group
			if e.nextLive(g) != before || e.n(g).parent != id {
				e.unlink(g)
				e.insert(id, g, before)
			}
			before = g
		}
	}
	bindItems[T](items, update)
}
