package uses_test

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/internal/nativehost"
	"github.com/egoist/mygo/native/internal/roundtrip"
	"github.com/egoist/mygo/native/internal/roundtrip/uses"
)

func init() { runtime.LockOSThread() }

// TestMain runs what the module does on the main thread there, as an app
// does, and the tests beside it.
func TestMain(m *testing.M) {
	calls := make(chan func())
	var onMain atomic.Bool
	nativehost.OnUI = func(fn func()) {
		if onMain.Load() {
			fn()
			return
		}
		done := make(chan struct{})
		calls <- func() { fn(); close(done) }
		<-done
	}
	go func() { os.Exit(m.Run()) }()
	for fn := range calls {
		onMain.Store(true)
		fn()
		onMain.Store(false)
	}
}

// Go wraps the Stage on the test's goroutine, where its class does not
// conform to it.
func TestMainActorConformance(t *testing.T) {
	s := mixer(t).Stage()
	if s == nil {
		t.Fatal("no Stage")
	}
	if n := s.Raise(1); n != 2 {
		t.Fatalf("Raise = %d", n)
	}
}

// Go wraps the Stage on the main thread, where its class conforms to it, and
// calls it elsewhere, which must fail rather than run the main actor's code
// there. Swift ends the process, so that this runs the test in another.
func TestMainActorConformanceElsewhere(t *testing.T) {
	m := mixer(t)
	if os.Getenv("MYGO_TEST_STAGE") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMainActorConformanceElsewhere$")
		cmd.Env = append(os.Environ(), "MYGO_TEST_STAGE=1")
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "wrong type for Stage") {
			t.Fatalf("Any off the main thread: %v\n%.2000s", err, out)
		}
		return
	}
	var s uses.Stage
	nativehost.OnUI(func() { s = m.Stage() })
	if n := s.Raise(1); n != 2 {
		t.Fatalf("Raise = %d", n)
	}
	s.Any()
}

// mixer makes the module's implementation, skipping where it is not built:
// mygo native build -target host native/internal/roundtrip/uses.
func mixer(t *testing.T) uses.Mixer {
	t.Helper()
	m, err := uses.NewMixer()
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip("no implementation on this platform")
	}
	if err != nil && strings.Contains(err.Error(), "mygo native build") {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestOtherModule(t *testing.T) {
	m := mixer(t)
	p, err := m.Pair(uses.Pair{R: roundtrip.Record{Name: "r", Counts: []int{1, 2, 3}, Inner: roundtrip.Inner{X: 1, Y: 2}, Kind: roundtrip.KindC}})
	if err != nil || p.N != 6 || p.R.Name != "r" || p.R.Kind != roundtrip.KindC || p.Inner == nil || *p.Inner != (roundtrip.Inner{X: 1, Y: 2}) {
		t.Fatalf("Pair = %+v, %v", p, err)
	}
	if got := m.Kinds([]roundtrip.Record{{Kind: roundtrip.KindB}, {Kind: roundtrip.KindA}}); !slices.Equal(got, []roundtrip.Kind{roundtrip.KindB, roundtrip.KindA}) {
		t.Fatalf("Kinds = %v", got)
	}
	e, err := roundtrip.NewEcho()
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.Counter(7)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := m.Next(c), c.Next(); a != 7 || b != 8 {
		t.Fatalf("Next = %d, then %d", a, b)
	}
}
