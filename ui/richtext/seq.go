package richtext

// seq is a persistent sequence: an AVL tree whose leaves hold up to
// seqChunk items each, as internal/rope's leaves hold text, and whose
// nodes count the items below them and, for items implementing weighted,
// their total weight. Replacing items copies the leaves it touches and the
// path to them and shares the rest with the sequence before it, so a
// version is a pointer, kept as long as wanted. Text keeps its paragraphs
// and each paragraph's attribute runs in one.
type seq[T any] struct {
	left, right *seq[T]
	items       []T // only leaves hold items
	n, height   int
	w           int
}

type weighted interface{ weight() int }

func itemsWeight[T any](items []T) int {
	if len(items) == 0 {
		return 0
	}
	if _, ok := any(items).([]richPara); ok {
		return 0
	}
	if runs, ok := any(items).([]attrRun); ok {
		w := 0
		for i := range runs {
			w += runs[i].n
		}
		return w
	}
	if _, ok := any(&items[0]).(weighted); !ok {
		return 0
	}
	w := 0
	for i := range items {
		w += any(&items[i]).(weighted).weight()
	}
	return w
}

const seqChunk = 32

func seqLen[T any](s *seq[T]) int {
	if s == nil {
		return 0
	}
	return s.n
}

func seqHeight[T any](s *seq[T]) int {
	if s == nil {
		return 0
	}
	return s.height
}

// seqWeight returns the total weight of the items in s.
func seqWeight[T any](s *seq[T]) int {
	if s == nil {
		return 0
	}
	return s.w
}

func seqLeaf[T any](items []T) *seq[T] {
	if len(items) == 0 {
		return nil
	}
	items = items[:len(items):len(items)]
	return &seq[T]{items: items, n: len(items), height: 1, w: itemsWeight(items)}
}

func seqLeafWeighted[T any](items []T, w int) *seq[T] {
	if len(items) == 0 {
		return nil
	}
	items = items[:len(items):len(items)]
	return &seq[T]{items: items, n: len(items), height: 1, w: w}
}

func seqBranch[T any](a, b *seq[T]) *seq[T] {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return &seq[T]{left: a, right: b, n: a.n + b.n, height: 1 + max(a.height, b.height), w: a.w + b.w}
}

func seqBalance[T any](s *seq[T]) *seq[T] {
	if seqHeight(s.left)-seqHeight(s.right) > 1 {
		a := s.left
		if seqHeight(a.left) < seqHeight(a.right) {
			b := a.right
			a = seqBranch(seqBranch(a.left, b.left), b.right)
		}
		return seqBranch(a.left, seqBranch(a.right, s.right))
	}
	if seqHeight(s.right)-seqHeight(s.left) > 1 {
		b := s.right
		if seqHeight(b.right) < seqHeight(b.left) {
			a := b.left
			b = seqBranch(a.left, seqBranch(a.right, b.right))
		}
		return seqBranch(seqBranch(s.left, b.left), b.right)
	}
	return s
}

// seqJoin returns the items of a followed by those of b.
func seqJoin[T any](a, b *seq[T]) *seq[T] {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.left == nil && b.left == nil && a.n+b.n <= seqChunk {
		items := make([]T, 0, a.n+b.n)
		return &seq[T]{items: append(append(items, a.items...), b.items...), n: a.n + b.n, height: 1, w: a.w + b.w}
	}
	if a.height > b.height+1 {
		return seqBalance(seqBranch(a.left, seqJoin(a.right, b)))
	}
	if b.height > a.height+1 {
		return seqBalance(seqBranch(seqJoin(a, b.left), b.right))
	}
	return seqBranch(a, b)
}

// seqBuildNodes returns the exact number of nodes built by halving n until
// each leaf holds at most seqChunk items. At every halving level all sub-slice
// lengths differ by at most 1 (lo and lo+1), so the count runs in O(log n).
func seqBuildNodes(n int) int {
	lo, cLo, cHi := n, 1, 0
	leaves := 0
	for cLo > 0 || cHi > 0 {
		if lo <= seqChunk {
			leaves += cLo
			cLo = 0
		}
		if lo+1 <= seqChunk {
			leaves += cHi
			cHi = 0
		}
		if cLo == 0 && cHi == 0 {
			break
		}
		nextLo := lo / 2
		var nLo, nHi int
		if cLo > 0 {
			if lo%2 == 0 {
				nLo += 2 * cLo
			} else {
				nLo += cLo
				nHi += cLo
			}
		}
		if cHi > 0 {
			if (lo+1)%2 == 0 {
				nHi += 2 * cHi
			} else {
				nLo += cHi
				nHi += cHi
			}
		}
		lo, cLo, cHi = nextLo, nLo, nHi
	}
	return 2*leaves - 1
}

// seqBuild returns a sequence of items, which it keeps.
func seqBuild[T any](items []T) *seq[T] {
	if len(items) <= seqChunk {
		return seqLeaf(items)
	}
	// Allocate the balanced tree's nodes from bounded contiguous slabs so
	// large builds avoid one heap allocation per node while small edits
	// cannot pin an unbounded backing array.
	rem := seqBuildNodes(len(items))
	var slab []seq[T]
	alloc := func(n seq[T]) *seq[T] {
		if len(slab) == cap(slab) {
			slab = make([]seq[T], 0, min(rem, 128))
		}
		rem--
		slab = append(slab, n)
		return &slab[len(slab)-1]
	}
	var build func([]T) *seq[T]
	build = func(s []T) *seq[T] {
		if len(s) <= seqChunk {
			s = s[:len(s):len(s)]
			return alloc(seq[T]{items: s, n: len(s), height: 1, w: itemsWeight(s)})
		}
		m := len(s) / 2
		a := build(s[:m:m])
		b := build(s[m:len(s):len(s)])
		return alloc(seq[T]{left: a, right: b, n: a.n + b.n, height: 1 + max(a.height, b.height), w: a.w + b.w})
	}
	return build(items)
}

// seqSplit returns the items before index at and those from it.
func seqSplit[T any](s *seq[T], at int) (*seq[T], *seq[T]) {
	if s == nil {
		return nil, nil
	}
	if at <= 0 {
		return nil, s
	}
	if at >= s.n {
		return s, nil
	}
	if s.left == nil {
		if s.w == 0 {
			return seqLeafWeighted(s.items[:at:at], 0), seqLeafWeighted(s.items[at:len(s.items):len(s.items)], 0)
		}
		lw := itemsWeight(s.items[:at])
		return seqLeafWeighted(s.items[:at:at], lw), seqLeafWeighted(s.items[at:len(s.items):len(s.items)], s.w-lw)
	}
	if at < s.left.n {
		a, b := seqSplit(s.left, at)
		return a, seqJoin(b, s.right)
	}
	a, b := seqSplit(s.right, at-s.left.n)
	return seqJoin(s.left, a), b
}

// seqSlice returns items from index from up to index to.
func seqSlice[T any](s *seq[T], from, to int) *seq[T] {
	if s == nil || from >= to || to <= 0 || from >= s.n {
		return nil
	}
	if from <= 0 && to >= s.n {
		return s
	}
	_, rest := seqSplit(s, from)
	mid, _ := seqSplit(rest, to-from)
	return mid
}

// seqReplace returns s with items i up to j replaced by items, which it
// keeps.
func seqReplace[T any](s *seq[T], i, j int, items []T) *seq[T] {
	if s == nil {
		return seqBuild(items)
	}
	if i < 0 {
		i = 0
	}
	if j > s.n {
		j = s.n
	}
	if j < i {
		j = i
	}
	oldLen := j - i
	if oldLen == 0 && len(items) == 0 {
		return s
	}
	if oldLen == 1 && len(items) == 1 {
		return seqSet(s, i, items[0])
	}
	// Fast path: when [i, j) falls within a single leaf and the spliced leaf
	// stays in [1, seqChunk], copy only that leaf and its root-to-leaf path
	// in a single node slab, avoiding tree splits, joins, and rotations.
	if out := seqReplaceInLeaf(s, i, j, items); out != nil {
		return out
	}
	// Fast path: when replacing a contiguous range with the exact same number
	// of items across multiple leaves, update touched subtrees in place.
	if oldLen == len(items) {
		return seqSetRange(s, i, items)
	}
	left, rest := seqSplit(s, i)
	_, right := seqSplit(rest, oldLen)
	return seqJoin(seqJoin(left, seqBuild(items)), right)
}

func seqReplaceInLeaf[T any](s *seq[T], i, j int, items []T) *seq[T] {
	var path [64]*seq[T]
	var wentLeft [64]bool
	depth := 0
	cur := s
	for cur.left != nil {
		ln := cur.left.n
		if j <= ln {
			path[depth] = cur
			wentLeft[depth] = true
			cur = cur.left
			depth++
		} else if i >= ln {
			path[depth] = cur
			wentLeft[depth] = false
			i -= ln
			j -= ln
			cur = cur.right
			depth++
		} else {
			return nil
		}
	}
	newLen := len(cur.items) - (j - i) + len(items)
	if newLen < 1 || newLen > seqChunk {
		return nil
	}
	newItems := make([]T, newLen)
	copy(newItems, cur.items[:i])
	copy(newItems[i:], items)
	copy(newItems[i+len(items):], cur.items[j:])
	newW := itemsWeight(newItems)
	nodes := make([]seq[T], depth+1)
	child := &nodes[depth]
	*child = seq[T]{items: newItems, n: newLen, height: 1, w: newW}
	for d := depth - 1; d >= 0; d-- {
		p := path[d]
		node := &nodes[d]
		if wentLeft[d] {
			*node = seq[T]{left: child, right: p.right, n: child.n + p.right.n, height: p.height, w: child.w + p.right.w}
		} else {
			*node = seq[T]{left: p.left, right: child, n: p.left.n + child.n, height: p.height, w: p.left.w + child.w}
		}
		child = node
	}
	return child
}

// seqSetRange replaces items starting at from with items (same count) without
// altering tree topology or heights.
func seqSetRange[T any](s *seq[T], from int, items []T) *seq[T] {
	if len(items) == 0 {
		return s
	}
	if len(items) == 1 {
		return seqSet(s, from, items[0])
	}
	if out := seqReplaceInLeaf(s, from, from+len(items), items); out != nil {
		return out
	}
	to := from + len(items)
	remNodes, remItems := seqCountRange(s, from, to)
	st := seqRangeState[T]{remNodes: remNodes, remItems: remItems}
	return st.update(s, items, from, to, 0)
}

func seqCountRange[T any](cur *seq[T], lo, hi int) (nodes, items int) {
	if cur.left == nil {
		return 1, len(cur.items)
	}
	nodes = 1
	ln := cur.left.n
	if lo < ln {
		n, it := seqCountRange(cur.left, lo, min(hi, ln))
		nodes += n
		items += it
	}
	if hi > ln {
		n, it := seqCountRange(cur.right, max(lo-ln, 0), hi-ln)
		nodes += n
		items += it
	}
	return nodes, items
}

type seqRangeState[T any] struct {
	nodeSlab []seq[T]
	itemSlab []T
	remNodes int
	remItems int
}

func (st *seqRangeState[T]) allocNode(n seq[T]) *seq[T] {
	if len(st.nodeSlab) == cap(st.nodeSlab) {
		st.nodeSlab = make([]seq[T], 0, min(st.remNodes, 64))
	}
	st.remNodes--
	st.nodeSlab = append(st.nodeSlab, n)
	return &st.nodeSlab[len(st.nodeSlab)-1]
}

func (st *seqRangeState[T]) allocItems(n int) []T {
	if len(st.itemSlab)+n > cap(st.itemSlab) {
		st.itemSlab = make([]T, 0, max(min(st.remItems, 256), n))
	}
	st.remItems -= n
	a := len(st.itemSlab)
	st.itemSlab = st.itemSlab[:a+n]
	return st.itemSlab[a : a+n : a+n]
}

func (st *seqRangeState[T]) update(cur *seq[T], items []T, lo, hi, srcOff int) *seq[T] {
	if cur.left == nil {
		dst := st.allocItems(len(cur.items))
		if lo > 0 {
			copy(dst[:lo], cur.items[:lo])
		}
		copy(dst[lo:hi], items[srcOff:srcOff+(hi-lo)])
		if hi < len(cur.items) {
			copy(dst[hi:], cur.items[hi:])
		}
		return st.allocNode(seq[T]{items: dst, n: cur.n, height: 1, w: itemsWeight(dst)})
	}
	ln := cur.left.n
	l, r := cur.left, cur.right
	if lo < ln {
		l = st.update(l, items, lo, min(hi, ln), srcOff)
	}
	if hi > ln {
		lSkip := max(ln-lo, 0)
		r = st.update(r, items, max(lo-ln, 0), hi-ln, srcOff+lSkip)
	}
	return st.allocNode(seq[T]{left: l, right: r, n: cur.n, height: cur.height, w: l.w + r.w})
}

// seqAt returns item i.
func seqAt[T any](s *seq[T], i int) *T {
	for s.left != nil {
		if i < s.left.n {
			s = s.left
		} else {
			i -= s.left.n
			s = s.right
		}
	}
	return &s.items[i]
}

// seqSetCopyLimit caps in-place leaf copying in seqSet: larger leaves split
// around the edited item without copying untouched siblings, keeping both
// single cold edits and repeated edits on the same item cheap.
const seqSetCopyLimit = 8

type seqNodePool[T any] struct {
	buf []seq[T]
}

func (p *seqNodePool[T]) leaf(items []T, w int) *seq[T] {
	if len(items) == 0 {
		return nil
	}
	items = items[:len(items):len(items)]
	n := seq[T]{items: items, n: len(items), height: 1, w: w}
	if len(p.buf) < cap(p.buf) {
		p.buf = append(p.buf, n)
		return &p.buf[len(p.buf)-1]
	}
	return &seq[T]{items: items, n: len(items), height: 1, w: w}
}

func (p *seqNodePool[T]) branch(a, b *seq[T]) *seq[T] {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if len(p.buf) < cap(p.buf) {
		p.buf = append(p.buf, seq[T]{left: a, right: b, n: a.n + b.n, height: 1 + max(a.height, b.height), w: a.w + b.w})
		return &p.buf[len(p.buf)-1]
	}
	return &seq[T]{left: a, right: b, n: a.n + b.n, height: 1 + max(a.height, b.height), w: a.w + b.w}
}

func (p *seqNodePool[T]) balance(s *seq[T]) *seq[T] {
	if seqHeight(s.left)-seqHeight(s.right) > 1 {
		a := s.left
		if seqHeight(a.left) < seqHeight(a.right) {
			b := a.right
			a = p.branch(p.branch(a.left, b.left), b.right)
		}
		return p.branch(a.left, p.branch(a.right, s.right))
	}
	if seqHeight(s.right)-seqHeight(s.left) > 1 {
		b := s.right
		if seqHeight(b.right) < seqHeight(b.left) {
			a := b.left
			b = p.branch(a.left, p.branch(a.right, b.right))
		}
		return p.branch(p.branch(s.left, b.left), b.right)
	}
	return s
}

// seqSplitLeafAndRebalance replaces the leaf at path[depth-1] with up to three
// leaves (left, mid, right) and rebalances AVL heights up to the root using a
// single contiguous node slab.
func seqSplitLeafAndRebalance[T any](path *[64]*seq[T], wentLeft *[64]bool, depth int,
	leftItems []T, lw int, midItems []T, mw int, rightItems []T, rw int) *seq[T] {
	// Up to 5 local nodes (3 leaves + 2 branches) plus at most depth+6 path
	// and rotation nodes fit in one bounded slab.
	pool := seqNodePool[T]{buf: make([]seq[T], 0, depth+11)}
	left := pool.leaf(leftItems, lw)
	mid := pool.leaf(midItems, mw)
	right := pool.leaf(rightItems, rw)
	var sub *seq[T]
	if depth > 0 && !wentLeft[depth-1] {
		sub = pool.branch(left, pool.branch(mid, right))
	} else {
		sub = pool.branch(pool.branch(left, mid), right)
	}
	for d := depth - 1; d >= 0; d-- {
		p := path[d]
		if wentLeft[d] {
			sub = pool.balance(pool.branch(sub, p.right))
		} else {
			sub = pool.balance(pool.branch(p.left, sub))
		}
	}
	return sub
}

// seqSet returns s with item i replaced by v.
func seqSet[T any](s *seq[T], i int, v T) *seq[T] {
	var path [64]*seq[T]
	var wentLeft [64]bool
	depth := 0
	cur := s
	for cur.left != nil {
		path[depth] = cur
		if i < cur.left.n {
			wentLeft[depth] = true
			cur = cur.left
		} else {
			wentLeft[depth] = false
			i -= cur.left.n
			cur = cur.right
		}
		depth++
	}
	if len(cur.items) <= seqSetCopyLimit {
		items := make([]T, len(cur.items))
		copy(items, cur.items)
		var newW int
		if runs, ok := any(items).([]attrRun); ok {
			oldW := runs[i].n
			items[i] = v
			newW = cur.w - oldW + runs[i].n
		} else {
			items[i] = v
			newW = itemsWeight(items)
		}
		nodes := make([]seq[T], depth+1)
		child := &nodes[depth]
		*child = seq[T]{items: items, n: cur.n, height: 1, w: newW}
		for d := depth - 1; d >= 0; d-- {
			p := path[d]
			node := &nodes[d]
			if wentLeft[d] {
				*node = seq[T]{left: child, right: p.right, n: p.n, height: p.height, w: child.w + p.right.w}
			} else {
				*node = seq[T]{left: p.left, right: child, n: p.n, height: p.height, w: p.left.w + child.w}
			}
			child = node
		}
		return child
	}
	// Large leaf: share the untouched prefix and suffix slices instead of
	// copying all len(cur.items) elements. Subsequent edits on item i then hit
	// the 1-item leaf fast path above.
	midItems := make([]T, 1)
	midItems[0] = v
	midW := itemsWeight(midItems)
	var lw, rw int
	if cur.w != 0 {
		lw = itemsWeight(cur.items[:i])
		oldW := itemsWeight(cur.items[i : i+1])
		rw = cur.w - lw - oldW
	}
	return seqSplitLeafAndRebalance(&path, &wentLeft, depth,
		cur.items[:i:i], lw, midItems, midW, cur.items[i+1:len(cur.items):len(cur.items)], rw)
}

// seqEach calls fn with the items from index from on, and their indices,
// until it returns false.
func seqEach[T any](s *seq[T], from int, fn func(i int, v *T) bool) bool {
	return seqWalk(s, from, 0, fn)
}

func seqWalk[T any](s *seq[T], from, base int, fn func(i int, v *T) bool) bool {
	if s == nil || from >= s.n {
		return true
	}
	if s.left == nil {
		for k := max(from, 0); k < len(s.items); k++ {
			if !fn(base+k, &s.items[k]) {
				return false
			}
		}
		return true
	}
	if from < s.left.n && !seqWalk(s.left, from, base, fn) {
		return false
	}
	return seqWalk(s.right, from-s.left.n, base+s.left.n, fn)
}

// seqLocate returns the index, preceding weight, and item pointer for the
// first item whose cumulative weight reaches x (1-based, x >= 1), assuming
// every item's weight is strictly positive. If x exceeds the sequence's total
// weight, it returns seqLen(s), seqWeight(s), nil.
func seqLocate[T any](s *seq[T], x int) (index, before int, item *T) {
	for s != nil {
		if s.left == nil {
			if runs, ok := any(s.items).([]attrRun); ok {
				for k := range runs {
					w := runs[k].n
					if before+w >= x {
						return index + k, before, &s.items[k]
					}
					before += w
				}
				return index + len(runs), before, nil
			}
			for k := range s.items {
				w := any(&s.items[k]).(weighted).weight()
				if before+w >= x {
					return index + k, before, &s.items[k]
				}
				before += w
			}
			return index + len(s.items), before, nil
		}
		if before+s.left.w >= x {
			s = s.left
		} else {
			before += s.left.w
			index += s.left.n
			s = s.right
		}
	}
	return index, before, nil
}

// seqSharedPrefix returns how many leading items a and b share, up to
// limit. Identical subtrees aligned at the same offset are skipped by
// pointer comparison, so comparing two versions edited in one place costs
// the path to the edit rather than the unchanged sequence around it.
func seqSharedPrefix[T any](a, b *seq[T], limit int, same func(x, y *T) bool) int {
	return seqPrefixAt(a, 0, b, 0, limit, same)
}

func seqPrefixAt[T any](a *seq[T], ao int, b *seq[T], bo int, limit int, same func(x, y *T) bool) int {
	count := 0
	for a != nil && b != nil && limit > 0 && ao < a.n && bo < b.n {
		limit = min(limit, a.n-ao, b.n-bo)
		if a == b && ao == bo {
			return count + limit
		}
		if a.left == nil || b.left == nil {
			return count + seqLeafPrefix(a, ao, b, bo, limit, same)
		}
		an, bn := a.left.n, b.left.n
		var n, k int
		switch {
		case ao < an && bo < bn:
			n = min(limit, min(an-ao, bn-bo))
			k = seqPrefixAt(a.left, ao, b.left, bo, n, same)
		case ao >= an && bo >= bn:
			a, ao, b, bo = a.right, ao-an, b.right, bo-bn
			continue
		case ao < an:
			n = min(limit, min(an-ao, b.n-bo))
			k = seqPrefixAt(a.left, ao, b.right, bo-bn, n, same)
		default:
			n = min(limit, min(a.n-ao, bn-bo))
			k = seqPrefixAt(a.right, ao-an, b.left, bo, n, same)
		}
		if k < n {
			return count + k
		}
		count, limit, ao, bo = count+k, limit-k, ao+k, bo+k
	}
	return count
}

func seqLeafPrefix[T any](a *seq[T], ao int, b *seq[T], bo int, limit int, same func(x, y *T) bool) int {
	i := 0
	if a.left == nil && b.left == nil {
		n := min(limit, len(a.items)-ao, len(b.items)-bo)
		for i < n && same(&a.items[ao+i], &b.items[bo+i]) {
			i++
		}
		return i
	}
	if a.left == nil {
		n := min(limit, len(a.items)-ao)
		for i < n && same(&a.items[ao+i], seqAt(b, bo+i)) {
			i++
		}
		return i
	}
	n := min(limit, len(b.items)-bo)
	for i < n && same(seqAt(a, ao+i), &b.items[bo+i]) {
		i++
	}
	return i
}

// seqEachBack calls fn with the items from index from down to 0, and their
// indices, until fn returns false.
func seqEachBack[T any](s *seq[T], from int, fn func(i int, v *T) bool) bool {
	if s == nil || from < 0 {
		return true
	}
	return seqWalkBack(s, min(from, s.n-1), 0, fn)
}

func seqWalkBack[T any](s *seq[T], from, base int, fn func(i int, v *T) bool) bool {
	if s == nil || from < 0 {
		return true
	}
	if s.left == nil {
		for k := min(from, len(s.items)-1); k >= 0; k-- {
			if !fn(base+k, &s.items[k]) {
				return false
			}
		}
		return true
	}
	if from >= s.left.n && !seqWalkBack(s.right, from-s.left.n, base+s.left.n, fn) {
		return false
	}
	return seqWalkBack(s.left, min(from, s.left.n-1), base, fn)
}

// seqCursor iterates a seq forward in O(1) amortized time with zero heap
// allocations (AVL height is bounded well below 64).
type seqCursor[T any] struct {
	stack [64]*seq[T]
	top   int
	leaf  *seq[T]
	pos   int
}

func (c *seqCursor[T]) init(s *seq[T], from int) {
	c.top = 0
	c.leaf = nil
	c.pos = 0
	if s == nil || from >= s.n {
		return
	}
	if from < 0 {
		from = 0
	}
	for s.left != nil {
		if from < s.left.n {
			c.stack[c.top] = s.right
			c.top++
			s = s.left
		} else {
			from -= s.left.n
			s = s.right
		}
	}
	c.leaf = s
	c.pos = from
}

func (c *seqCursor[T]) next() *T {
	for c.leaf != nil {
		if c.pos < len(c.leaf.items) {
			v := &c.leaf.items[c.pos]
			c.pos++
			return v
		}
		if c.top == 0 {
			c.leaf = nil
			return nil
		}
		c.top--
		s := c.stack[c.top]
		for s.left != nil {
			c.stack[c.top] = s.right
			c.top++
			s = s.left
		}
		c.leaf = s
		c.pos = 0
	}
	return nil
}
