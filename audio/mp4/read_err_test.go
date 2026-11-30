package mp4_test

import (
	"bytes"
	"errors"
	"testing"

	_ "github.com/egoist/mygo/audio/flac"
	"github.com/egoist/mygo/audio/internal/audiotest"
	"github.com/egoist/mygo/audio/mp4"
)

// A fragment's header that fails to read is the decoder's error, not the
// end of the file. The reader has the first fragment (moof at 809) but not
// the second one's header (the box at 15298).
func TestFragmentReadError(t *testing.T) {
	b := audiotest.Read(t, "../flac/testdata/fragmented.m4a")
	r := &coming{bytes.NewReader(b), 15300}
	d, err := mp4.NewDecoder(r)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]float32, 2*4096)
	got := 0
	for {
		n, err := d.Read(buf)
		got += n
		if err != nil {
			if !errors.Is(err, errNotYet) {
				t.Fatalf("after %d samples: %v, want %v", got, err, errNotYet)
			}
			return
		}
		if n == 0 {
			t.Fatalf("the decoder stopped after %d samples without the read error", got)
		}
	}
}
