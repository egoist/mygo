package diff

// Myers's algorithm in linear space, as git's xdiff runs it (xdiffi.c):
// the middle snake of each region splits it in two, until the cost of a
// region passes a limit, where the furthest diagonals reached split it,
// which bounds the time on large unrelated texts at the price of a
// minimal diff.

const (
	maxCostMin = 256 // XDL_MAX_COST_MIN
	lineMax    = int32(1<<30 - 1)
)

func (d *differ) myers(a0, a1, b0, b1 int) {
	n := (a1 - a0) + (b1 - b0) + 3
	cost := 1
	for cost*cost < n {
		cost <<= 1
	}
	d.myersExtra = max(cost, maxCostMin)
	d.recsCmp(a0, a1, b0, b1, false)
}

func (d *differ) recsCmp(off1, lim1, off2, lim2 int, needMin bool) {
	for off1 < lim1 && off2 < lim2 && d.a[off1] == d.b[off2] {
		off1++
		off2++
	}
	for off1 < lim1 && off2 < lim2 && d.a[lim1-1] == d.b[lim2-1] {
		lim1--
		lim2--
	}
	if off1 == lim1 || off2 == lim2 {
		d.mark(off1, lim1, off2, lim2)
		return
	}
	i1, i2, minLo, minHi := d.split(off1, lim1, off2, lim2, needMin)
	d.recsCmp(off1, i1, off2, i2, minLo)
	d.recsCmp(i1, lim1, i2, lim2, minHi)
}

// split finds where to split a[off1:lim1] and b[off2:lim2]: the middle
// snake, or past the cost limit the best diagonal reached.
//
// Forward diagonals are centered at fmid (index fbase+k) and backward
// diagonals at bmid (index bbase+k) in a dynamically grown int32 window so
// low-edit-distance diffs on large inputs only touch a small L1-resident
// slice instead of allocating O(N+M) diagonals up front.
func (d *differ) split(off1, lim1, off2, lim2 int, needMin bool) (int, int, bool, bool) {
	ha1, ha2 := d.a, d.b
	dmin, dmax := off1-lim2, lim1-off2
	maxHalf := (lim1 - off1) + (lim2 - off2) + 3
	half := min(64, maxHalf)
	if capHalf := (len(d.myersV) - 2) / 4; capHalf > half {
		half = min(capHalf, maxHalf)
	}
	stride := 2*half + 1
	if len(d.myersV) < 2*stride {
		d.myersV = make([]int32, 2*stride)
	}
	vf, vb := d.myersV[:stride], d.myersV[stride:2*stride]
	fmid, bmid := off1-off2, lim1-lim2
	fbase, bbase := half-fmid, half-bmid
	odd := (fmid-bmid)&1 != 0
	fmin, fmax := fmid, fmid
	bmin, bmax := bmid, bmid
	vf[half] = int32(off1)
	vb[half] = int32(lim1)
	for ec := 1; ; ec++ {
		if ec+1 >= half && half < maxHalf {
			newHalf := min(max(half*2, ec+2), maxHalf)
			newStride := 2*newHalf + 1
			newV := make([]int32, 2*newStride)
			newVf, newVb := newV[:newStride], newV[newStride:2*newStride]
			shift := newHalf - half
			fLo, fHi := max(0, fbase+fmin-1), min(stride, fbase+fmax+2)
			copy(newVf[fLo+shift:], vf[fLo:fHi])
			bLo, bHi := max(0, bbase+bmin-1), min(stride, bbase+bmax+2)
			copy(newVb[bLo+shift:], vb[bLo:bHi])
			half, stride = newHalf, newStride
			d.myersV = newV
			vf, vb = newVf, newVb
			fbase, bbase = half-fmid, half-bmid
		}
		// Forward.
		if fmin > dmin {
			fmin--
			vf[fbase+fmin-1] = -1
		} else {
			fmin++
		}
		if fmax < dmax {
			fmax++
			vf[fbase+fmax+1] = -1
		} else {
			fmax--
		}
		for k := fmax; k >= fmin; k -= 2 {
			var i1 int
			if vf[fbase+k-1] >= vf[fbase+k+1] {
				i1 = int(vf[fbase+k-1]) + 1
			} else {
				i1 = int(vf[fbase+k+1])
			}
			max1 := min(lim1, lim2+k)
			if i1 < max1 && ha1[i1] == ha2[i1-k] {
				i1++
				if i1 < max1 {
					s1 := ha1[i1:max1]
					s2 := ha2[i1-k : max1-k]
					_ = s2[len(s1)-1]
					j := 0
					for j < len(s1) && s1[j] == s2[j] {
						j++
					}
					i1 += j
				}
			}
			vf[fbase+k] = int32(i1)
			if odd && bmin <= k && k <= bmax && int(vb[bbase+k]) <= i1 {
				return i1, i1 - k, true, true
			}
		}
		// Backward.
		if bmin > dmin {
			bmin--
			vb[bbase+bmin-1] = lineMax
		} else {
			bmin++
		}
		if bmax < dmax {
			bmax++
			vb[bbase+bmax+1] = lineMax
		} else {
			bmax--
		}
		for k := bmax; k >= bmin; k -= 2 {
			var i1 int
			if vb[bbase+k-1] < vb[bbase+k+1] {
				i1 = int(vb[bbase+k-1])
			} else {
				i1 = int(vb[bbase+k+1]) - 1
			}
			min1 := max(off1, off2+k)
			if i1 > min1 && ha1[i1-1] == ha2[i1-k-1] {
				i1--
				if i1 > min1 {
					s1 := ha1[min1:i1]
					s2 := ha2[min1-k : i1-k]
					_ = s2[len(s1)-1]
					for j := len(s1) - 1; j >= 0 && s1[j] == s2[j]; j-- {
						i1--
					}
				}
			}
			vb[bbase+k] = int32(i1)
			if !odd && fmin <= k && k <= fmax && i1 <= int(vf[fbase+k]) {
				return i1, i1 - k, true, true
			}
		}
		if needMin || ec < d.myersExtra {
			continue
		}
		// Too costly: split where the furthest diagonals got.
		fbest, fbest1 := -1, -1
		for k := fmax; k >= fmin; k -= 2 {
			i1 := min(int(vf[fbase+k]), lim1)
			i2 := i1 - k
			if lim2 < i2 {
				i1, i2 = lim2+k, lim2
			}
			if fbest < i1+i2 {
				fbest, fbest1 = i1+i2, i1
			}
		}
		bbest, bbest1 := int(^uint(0)>>2), int(^uint(0)>>2)
		for k := bmax; k >= bmin; k -= 2 {
			i1 := min(lim1, max(off1, int(vb[bbase+k])))
			i2 := i1 - k
			if i2 < off2 {
				i1, i2 = off2+k, off2
			}
			if i1+i2 < bbest {
				bbest, bbest1 = i1+i2, i1
			}
		}
		if (lim1+lim2)-bbest < fbest-(off1+off2) {
			return fbest1, fbest - fbest1, true, false
		}
		return bbest1, bbest - bbest1, false, true
	}
}
