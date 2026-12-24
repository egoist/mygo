package native

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"
)

// The lists written at once are those Int and Float write, one by one.
func TestNumberLists(t *testing.T) {
	type small int8
	ints := []small{-128, -1, 0, 1, 127}
	floats := []float64{0, math.Copysign(0, -1), -1.5, math.Inf(1), math.MaxFloat64}
	big := []uint64{0, 1 << 63, math.MaxUint64}
	one, each := NewEncoder(), NewEncoder()
	defer one.release()
	defer each.release()
	EncodeInts(one, ints)
	EncodeFloats(one, floats)
	EncodeInts(one, big)
	EncodeInts(one, []int(nil))
	each.Len(len(ints))
	for _, x := range ints {
		each.Int(int64(x))
	}
	each.Len(len(floats))
	for _, x := range floats {
		each.Float(x)
	}
	each.Len(len(big))
	for _, x := range big {
		each.Uint(x)
	}
	each.Len(0)
	if !slices.Equal(one.b, each.b) {
		t.Fatalf("lists = %x, want %x", one.b, each.b)
	}
	d := &Decoder{b: one.b}
	if v := DecodeInts[small](d); !slices.Equal(v, ints) {
		t.Errorf("ints = %v", v)
	}
	if v := DecodeFloats[float64](d); !slices.Equal(v, floats) || !math.Signbit(v[1]) {
		t.Errorf("floats = %v", v)
	}
	if v := DecodeInts[uint64](d); !slices.Equal(v, big) {
		t.Errorf("uint64s = %v", v)
	}
	if v := DecodeInts[int](d); v != nil || d.Err() != nil || len(d.b) != 0 {
		t.Errorf("empty = %v, %v, %d bytes left", v, d.Err(), len(d.b))
	}
}

func FuzzDecodeNumberLists(f *testing.F) {
	for _, n := range []int64{0, 1, 2, 3, -1, math.MaxInt64, math.MinInt64, 1 << 61} {
		f.Add(append(binary.LittleEndian.AppendUint64(nil, uint64(n)), make([]byte, 16)...))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		d := &Decoder{b: b}
		if v := DecodeInts[int32](d); len(v)*8 > len(b) || d.Err() != nil && v != nil {
			t.Errorf("%d ints of %d bytes, %v", len(v), len(b), d.Err())
		}
		d = &Decoder{b: b}
		if v := DecodeFloats[float64](d); len(v)*8 > len(b) || d.Err() != nil && v != nil {
			t.Errorf("%d floats of %d bytes, %v", len(v), len(b), d.Err())
		}
	})
}
