package reactive

// A memo belongs to the owner it was made in, and goes when that owner
// does: from then on it keeps the last value it computed, and nothing
// tells its readers of a change ever again. Kept past its owner, on an
// object that outlives the component that made it, it is read stale,
// silently. Development builds and Tester report it two ways: a read of
// it (DisposedRead), and, since a reader may have read it for the last
// time before it went, a memo or effect still depending on it once the
// teardown that disposed it ended (DisposedDepended).

// DisposedRead, when set, is called when a memo disposed with its owner
// is read, by Get (peek false) or Peek. Reads while something is disposed
// (a cleanup) and reads by a memo, effect or body that is going too, as
// the bindings of an element playing its Exit, are not reported. ui sets
// it in development builds and Tester.
var DisposedRead func(memo Node, peek bool)

// DisposedDepended, when set, is called for a memo disposed with its
// owner that a memo or effect not going (dep) still depends on, once the
// teardown that disposed it ended: the outermost Dispose, batch or flush.
// dep read the memo while it lived, and the memo's changes will never
// reach it. A teardown that takes the memo and all its readers reports
// nothing. ui sets it in development builds and Tester.
var DisposedDepended func(memo, dep Node)

// gone is what the reports of disposed memos keep: memos, those disposed
// with readers while DisposedDepended was set, which settleGone checks
// once the teardown ends, and disposals, how many disposals run.
var gone struct {
	memos     []*node
	disposals int
	scopes    int
}

// DeferDisposedReports keeps dependent reports pending through one operation
// that can dispose several owners. It does not defer ordinary graph work.
func DeferDisposedReports() func() {
	gone.scopes++
	return func() {
		gone.scopes--
		if gone.memos != nil {
			settleGone()
		}
	}
}

// readDisposed reports a read of n, a disposed memo, unless what reads it
// is going too.
func readDisposed(n *node, peek bool) {
	if gone.disposals > 0 || readerGoing() {
		return
	}
	DisposedRead(Node{n}, peek)
}

// readerGoing reports whether what runs is going: a memo or effect
// disposed, or one, or a body, whose owners are.
func readerGoing() bool {
	if n := rt.observer; n != nil {
		return going(n)
	}
	if n := rt.ownerNode; n != nil && rt.owner == nil {
		return going(n)
	}
	return ownerGoing(rt.owner)
}

// going reports whether n, a memo or effect, is disposed, or its owners
// are: as the rows of a list that went, kept until their Exit ends.
func going(n *node) bool {
	return n.flags&disposed != 0 || ownerGoing(n.owner)
}

// ownerGoing reports whether o, or an owner it was made under, is
// disposed or being disposed.
func ownerGoing(o *Owner) bool {
	for ; o != nil; o = o.up {
		if o.disposed || o.disposing {
			return true
		}
	}
	return false
}

// keepGone notes n, a memo being disposed, for settleGone, when
// something reads it still.
func keepGone(n *node) {
	if n.kind == kindMemo && n.subs != nil {
		gone.memos = append(gone.memos, n)
	}
}

// settleGone reports the memos disposed since it last ran that a memo or
// effect not going still depends on, once no disposal, batch, flush or
// computation runs: what a teardown disposed together has gone by then.
func settleGone() {
	if gone.disposals > 0 || gone.scopes > 0 || rt.batch > 0 || rt.computing > 0 || rt.flushing || rt.count > 0 {
		return
	}
	memos := gone.memos
	gone.memos = nil
	type use struct{ memo, dep Node }
	var uses []use
	for _, m := range memos {
		for l := m.subs; l != nil; l = l.nextSub {
			if !going(l.obs) {
				uses = append(uses, use{Node{m}, Node{l.obs}})
			}
		}
	}
	if fn := DisposedDepended; fn != nil {
		for _, u := range uses {
			fn(u.memo, u.dep)
		}
	}
}

// runner is a memo or effect that tells the function it runs.
type runner interface{ runs() any }

func (m *Memo[T]) runs() any    { return m.fn }
func (e *Effect) runs() any     { return e.fn }
func (b *Binding[T]) runs() any { return b.read }
func (c watchComputer[T]) runs() any {
	return c.w.compute
}

// Func returns the function n runs: a memo's, an effect's, a binding's
// read or a watch's compute, nil for others. Reports tell where it was
// written.
func (n Node) Func() any {
	if f, ok := n.n.self.(runner); ok {
		return f.runs()
	}
	return nil
}

// Memo reports whether n is a memo.
func (n Node) Memo() bool { return n.n != nil && n.n.kind == kindMemo }
