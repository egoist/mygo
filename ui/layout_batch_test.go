package ui

import (
	"fmt"
	"github.com/egoist/mygo/style"
	"slices"
	"testing"
)

func BenchmarkScrollTextBatch(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		for _, k := range []int{1, 2, 10} {
			b.Run(fmt.Sprintf("rows%d/update%d", n, k), func(b *testing.B) {
				s := NewSignal("online")
				tt := NewTester(func() {
					ScrollView().Style(style.Height(600)).Children(func() {
						for i := range n {
							if i < k {
								Text(func() string { return s.Get() })
							} else {
								Text("online")
							}
						}
					})
				}, 800, 600)
				tt.Frame()
				b.ReportAllocs()
				for i := 0; b.Loop(); i++ {
					if i%2 == 0 {
						s.Set("offline")
					} else {
						s.Set("online")
					}
					tt.Frame()
				}
			})
		}
	}
}

func TestScrollTextBatch(t *testing.T) {
	for _, nested := range []bool{false, true} {
		data := [48]string{}
		for i := range data {
			data[i] = fmt.Sprint("Row ", i)
		}
		makeView := func() (*Tester, []*Signal[string]) {
			ss := make([]*Signal[string], len(data))
			for i := range ss {
				ss[i] = NewSignal(data[i])
			}
			tt := NewTester(func() {
				ScrollView().Style(style.Height(400)).Children(func() {
					for i, s := range ss {
						if nested && i == 2 {
							Column().Children(func() { Text(s.Get) })
						} else {
							Text(s.Get)
						}
					}
				})
			}, 300, 400)
			tt.Frame()
			return tt, ss
		}
		tt, ss := makeView()
		for step, k := range []int{1, 2, 2, 2, 10, 16, 17, 2, 2} {
			for i := range k {
				data[i] = fmt.Sprintf("状态 %d %d", step, i)
				if step == 2 && i == 1 {
					data[i] += "\nmore\nlines"
				}
				ss[i].Set(data[i])
			}
			if step == 7 {
				ss[44].Set("outside")
				data[44] = "outside"
			}
			tt.Frame()
			ref, _ := makeView()
			if !slices.Equal(tt.Image().Pix, ref.Image().Pix) {
				t.Fatalf("nested=%v step=%d pixels differ", nested, step)
			}
			for _, label := range data[:12] {
				a, ok := tt.Find(label)
				b, visible := ref.Find(label)
				if a != b || ok != visible {
					t.Fatalf("step %d %q: %v != %v", step, label, a, b)
				}
			}
		}
	}
}

// Two independent text changes can share a frame without laying out
// the column. A later row growing must still invalidate the column.
func TestScrollTextBatchKeepsSlots(t *testing.T) {
	a, b := NewSignal("first"), NewSignal("second")
	tt := NewTester(func() {
		ScrollView().Style(style.Height(400)).Children(func() {
			Text(a.Get)
			for range 5 {
				Text("unchanged")
			}
			Text(b.Get)
			for range 90 {
				Text("tail")
			}
		})
	}, 300, 400)
	tt.Frame()
	for i, tc := range []struct {
		label  string
		layout bool
	}{
		{"updated", false}, {"two\nlines", true}, {"short", true}, {"again", false},
	} {
		a.Set(fmt.Sprint(i))
		b.Set(tc.label)
		before := tt.Stats().Arranged
		tt.Frame()
		if got := tt.Stats().Arranged != before; got != tc.layout {
			t.Errorf("step %d: layout=%t, want %t", i, got, tc.layout)
		}
		if !tt.HasText(tc.label) || !tt.HasText(fmt.Sprint(i)) {
			t.Errorf("missing update at step %d", i)
		}
	}
}
