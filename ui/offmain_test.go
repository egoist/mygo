//go:build !mygo_noinspector && !js

package ui

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/internal/wait"
)

func TestTesterOffMain(t *testing.T) {
	n := NewSignal(1)
	n.Set(0)
	next := 1
	tt := NewTester(func() {
		Button("Go").OnClick(func() {
			next++
			v := next
			done := make(chan bool)
			go func() {
				n.Get()
				n.Set(v)
				close(done)
			}()
			<-done
		})
	}, 300, 300)
	n.Get()
	n.Set(1)
	tt.Frame()
	if err := tt.Click("Go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	off := tt.OffMain()
	if len(off) != 2 || !strings.Contains(off[0], "A signal is read on a goroutine at ") || !strings.Contains(off[1], "A signal is written on a goroutine at ") {
		t.Fatalf("OffMain returned %q, want a read and a write", off)
	}
	for _, s := range off {
		if !strings.Contains(s, "offmain_test.go:") {
			t.Errorf("%q does not name the place", s)
		}
	}
	// A second click reports nothing new: each place once.
	if err := tt.Click("Go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.OffMain(); len(got) != 2 {
		t.Errorf("a second click reported %q, want the same two", got)
	}
	// A Tester made after a closed one reports nothing of it.
	tt.Close()
	tt2 := NewTester(func() { Text("clean") }, 100, 40)
	if got := tt2.OffMain(); len(got) != 0 {
		t.Errorf("a Tester after one closed reports %q", got)
	}
	tt2.Close()
}

func TestTesterOffMainSpawned(t *testing.T) {
	n := NewSignal(1)
	tt := NewTester(func() { Textf("n %d", n) }, 300, 300)
	defer tt.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		n.Get()
		n.Set(2)
	}()
	wait.For(t, "the goroutine to use the signal", done)
	got := tt.OffMain()
	if len(got) != 2 || !strings.Contains(got[0], "A signal is read on a goroutine at ") || !strings.Contains(got[1], "A signal is written on a goroutine at ") {
		t.Fatalf("OffMain returned %q, want a read and a write", got)
	}
	for _, s := range got {
		if !strings.Contains(s, "offmain_test.go:") {
			t.Errorf("%q does not name the place", s)
		}
	}
}

// Two Testers driven on parallel goroutines, their frames one at a time
// (testerBusy), do not report each other's goroutine, and closing one
// does not tear the reports down for the other.
func TestTestersOffMainInParallel(t *testing.T) {
	ns := [2]*Signal[int]{NewSignal(0), NewSignal(0)}
	var tts [2]*Tester
	var wg sync.WaitGroup
	// The baton keeps their frames and makings from overlapping, which
	// would panic (testerBusy): the goroutines use the graph in turns.
	baton := make(chan struct{}, 1)
	baton <- struct{}{}
	for i := range 2 {
		wg.Go(func() {
			<-baton
			tts[i] = NewTester(func() {
				Text(func() string { return fmt.Sprint(ns[i].Get()) })
			}, 100, 40)
			baton <- struct{}{}
			for range 3 {
				<-baton
				ns[i].Set(ns[i].Peek() + 1)
				tts[i].Frame()
				baton <- struct{}{}
			}
		})
	}
	wg.Wait()
	for i, tt := range tts {
		if got := tt.OffMain(); len(got) != 0 {
			t.Errorf("Tester %d, driven on a goroutine of its own, reports %q", i, got)
		}
	}
	// A goroutine using a signal is still reported once one closed: the
	// reports live while Testers do.
	tts[0].Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ns[1].Get()
		ns[1].Set(4) // a value it has not: an equal Set tells no one
	}()
	wait.For(t, "the goroutine to use the signal", done)
	got := tts[1].OffMain()
	if len(got) != 2 || !strings.Contains(got[0], "A signal is read on a goroutine at ") || !strings.Contains(got[1], "A signal is written on a goroutine at ") {
		t.Errorf("after a Tester closed, the other reports %q, want a read and a write", got)
	}
	tts[1].Close()
}

// Asking whether the goroutine running drives a Tester, which every
// write and untracked read does, allocates nothing: tests count what
// those cost.
func TestOnTesterMainAllocatesNothing(t *testing.T) {
	tt := NewTester(func() { Text("x") }, 50, 20)
	defer tt.Close()
	if a := testing.AllocsPerRun(100, func() { onTesterMain() }); a != 0 {
		t.Errorf("onTesterMain allocates %v times", a)
	}
}
