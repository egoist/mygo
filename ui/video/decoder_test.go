package video

import (
	"embed"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/ui"
)

// The packets of streams, which testdata/packets/make.go makes: picture n,
// of 48 at 24 a second, has luma 4n+16.
//
//go:embed testdata/packets/*.packets
var packetFiles embed.FS

const packetFrames = 48

var packetCodecs = map[string]Codec{
	"h264": H264, "h264_192x128": H264, "h264_hi10": H264,
	"hevc": HEVC, "hevc_main10": HEVC, "av1": AV1, "vp9": VP9,
}

// packetTime is when picture n of a sample shows.
func packetTime(n int) time.Duration {
	return time.Duration(float64(n)*1000/24+0.5) * time.Millisecond
}

// loadPackets reads a sample.
func loadPackets(t testing.TB, name string) (StreamConfig, []Packet) {
	t.Helper()
	b, err := packetFiles.ReadFile("testdata/packets/" + name + ".packets")
	if err != nil {
		t.Fatal(err)
	}
	num := func() int {
		n := binary.LittleEndian.Uint32(b)
		b = b[4:]
		return int(n)
	}
	take := func(n int) []byte {
		p := b[:n:n]
		b = b[n:]
		return p
	}
	c := StreamConfig{Codec: packetCodecs[name], Config: take(num())}
	c.Width, c.Height = num(), num()
	var pkts []Packet
	for len(b) > 0 {
		p := Packet{PTS: time.Duration(num()) * time.Millisecond, Key: num() != 0}
		p.Data = take(num())
		pkts = append(pkts, p)
	}
	if len(pkts) != packetFrames {
		t.Fatalf("%s has %d packets", name, len(pkts))
	}
	return c, pkts
}

// toAnnexB is a sample's stream as RTP gives it: its parameter sets before
// each keyframe, NAL units after start codes, and no Key.
func toAnnexB(t testing.TB, c StreamConfig, pkts []Packet) (StreamConfig, []Packet) {
	t.Helper()
	code := []byte{0, 0, 0, 1}
	var sets []byte
	add := func(nal []byte) { sets = append(append(sets, code...), nal...) }
	if c.Codec == HEVC {
		b := c.Config[23:]
		for range c.Config[22] {
			n := int(binary.BigEndian.Uint16(b[1:]))
			b = b[3:]
			for range n {
				l := int(binary.BigEndian.Uint16(b))
				if typ := nalType(HEVC, b[2:]); typ >= hevcVPS && typ <= hevcPPS {
					add(b[2 : 2+l])
				}
				b = b[2+l:]
			}
		}
	} else {
		b := c.Config[5:]
		for _, mask := range []byte{0x1f, 0xff} {
			n := int(b[0] & mask)
			b = b[1:]
			for range n {
				l := int(binary.BigEndian.Uint16(b))
				add(b[2 : 2+l])
				b = b[2+l:]
			}
		}
	}
	out := make([]Packet, len(pkts))
	for i, p := range pkts {
		var data []byte
		if p.Key {
			data = append(data, sets...)
		}
		if !eachLengthPrefixed(p.Data, 4, func(nal []byte) { data = append(append(data, code...), nal...) }) {
			t.Fatal("the sample's lengths do not fit")
		}
		out[i] = Packet{Data: data, PTS: p.PTS}
	}
	c.Config, c.Format, c.Width, c.Height = nil, AnnexB, 0, 0
	return c, out
}

// openDecoder makes a decoder, skipping the test where the system has none
// of the codec.
func openDecoder(t testing.TB, c StreamConfig) *Decoder {
	t.Helper()
	d, err := NewDecoder(c)
	skipUnsupported(t, err)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func skipUnsupported(t testing.TB, err error) {
	t.Helper()
	if errors.Is(err, ErrUnsupported) || errors.Is(err, errors.ErrUnsupported) {
		t.Skip(err)
	}
}

// feed gives a decoder packets, then flushes it, on a goroutine of its own,
// and returns where its error comes.
func feed(d *Decoder, pkts []Packet) <-chan error {
	errs := make(chan error, 1)
	go func() {
		for _, p := range pkts {
			if err := d.Decode(p); err != nil {
				errs <- err
				return
			}
		}
		errs <- d.Flush()
	}()
	return errs
}

// shot is what a test keeps of a picture.
type shot struct {
	pts   time.Duration
	frame int // by its luma
	w, h  int
}

// shoot reads a picture and releases it.
func shoot(t testing.TB, p *Picture) shot {
	t.Helper()
	pix := p.pic.RGBA(nil)
	if pix == nil {
		t.Fatal("a picture of no pixels")
	}
	// Video's range, 16 to 235, came out as 0 to 255.
	g := float64(pix[4*(p.Height/2*p.Width+p.Width/2)+1])
	s := shot{p.PTS, int(g*219/255/4 + 0.5), p.Width, p.Height}
	p.Release()
	return s
}

// takeAll takes a decoder's pictures until it has none left.
func takeAll(t testing.TB, d *Decoder, errs <-chan error) []shot {
	t.Helper()
	var shots []shot
	for {
		p, err := d.Next()
		if err == io.EOF {
			break
		}
		skipUnsupported(t, err)
		if err != nil {
			t.Fatalf("after %d pictures: %v", len(shots), err)
		}
		shots = append(shots, shoot(t, p))
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	return shots
}

// checkShots checks that pictures are those of a sample from from on, each
// once, in order, at its time and of its size.
func checkShots(t testing.TB, shots []shot, from, w, h int, offset time.Duration) {
	t.Helper()
	if len(shots) != packetFrames-from {
		t.Errorf("%d pictures, want %d", len(shots), packetFrames-from)
	}
	for i, s := range shots {
		n := from + i
		if s.frame != n || s.pts != packetTime(n)+offset || s.w != w || s.h != h {
			t.Fatalf("picture %d is %+v, want frame %d at %v of %d×%d", i, s, n, packetTime(n)+offset, w, h)
		}
	}
}

func TestDecoder(t *testing.T) {
	for name := range packetCodecs {
		t.Run(name, func(t *testing.T) {
			c, pkts := loadPackets(t, name)
			d := openDecoder(t, c)
			errs := feed(d, pkts)
			if name == "h264_hi10" && noHi10 {
				// Which only the first packet tells.
				if _, err := d.Next(); err != nil && err != io.EOF {
					t.Skip(err)
				}
				t.Fatal("10-bit H.264 decodes, or ended without an error")
			}
			checkShots(t, takeAll(t, d, errs), 0, c.Width, c.Height, 0)
			if err := d.Decode(pkts[0]); err == nil {
				t.Error("Decode after Flush gave no error")
			}
		})
	}
}

// TestDecoderAnnexB decodes streams as RTP gives them, which nothing but
// their packets describes.
func TestDecoderAnnexB(t *testing.T) {
	for _, name := range []string{"h264", "h264_192x128", "hevc"} {
		t.Run(name, func(t *testing.T) {
			lp, pkts := loadPackets(t, name)
			c, pkts := toAnnexB(t, lp, pkts)
			d := openDecoder(t, c)
			checkShots(t, takeAll(t, d, feed(d, pkts)), 0, lp.Width, lp.Height, 0)
		})
	}
}

// TestDecoderChangesSize goes from a stream to one of another size, as a
// call does when its bandwidth changes: all the pictures of the first come
// before those of the second.
func TestDecoderChangesSize(t *testing.T) {
	c1, p1 := loadPackets(t, "h264")
	c2, p2 := loadPackets(t, "h264_192x128")
	c, a := toAnnexB(t, c1, p1)
	_, b := toAnnexB(t, c2, p2)
	const later = 2 * time.Second
	for i := range b {
		b[i].PTS += later
	}
	d := openDecoder(t, c)
	shots := takeAll(t, d, feed(d, slices.Concat(a, b)))
	if len(shots) != 2*packetFrames {
		t.Fatalf("%d pictures, want %d", len(shots), 2*packetFrames)
	}
	checkShots(t, shots[:packetFrames], 0, c1.Width, c1.Height, 0)
	checkShots(t, shots[packetFrames:], 0, c2.Width, c2.Height, later)
}

// TestDecoderStartsAtKeyframe joins a stream in its middle: the packets
// before a keyframe are passed over.
func TestDecoderStartsAtKeyframe(t *testing.T) {
	c, pkts := loadPackets(t, "h264_192x128")
	second := 1 + slices.IndexFunc(pkts[1:], func(p Packet) bool { return p.Key })
	d := openDecoder(t, c)
	checkShots(t, takeAll(t, d, feed(d, pkts[5:])), second, c.Width, c.Height, 0)

	d = openDecoder(t, c)
	errs := feed(d, pkts[5:second])
	if _, err := d.Next(); err == nil || err == io.EOF {
		t.Errorf("a stream of no keyframe gave %v", err)
	}
	if err := <-errs; err == nil {
		t.Error("Flush of a stream of no keyframe gave no error")
	}
}

// TestDecoderDamaged loses packets, and cuts one short: the stream goes on,
// whole again from the next keyframe.
func TestDecoderDamaged(t *testing.T) {
	c, pkts := loadPackets(t, "h264_192x128")
	second := 1 + slices.IndexFunc(pkts[1:], func(p Packet) bool { return p.Key })
	pkts[4].Data = pkts[4].Data[:len(pkts[4].Data)/2]
	pkts = slices.Delete(pkts, 7, 9)
	d := openDecoder(t, c)
	shots := takeAll(t, d, feed(d, pkts))
	if !slices.IsSortedFunc(shots, func(a, b shot) int { return int(a.pts - b.pts) }) {
		t.Errorf("out of order: %v", shots)
	}
	i := slices.IndexFunc(shots, func(s shot) bool { return s.pts >= packetTime(second) })
	if i < 1 {
		t.Fatalf("no pictures on both sides of the second keyframe: %v", shots)
	}
	checkShots(t, shots[i:], second, c.Width, c.Height, 0)
}

// TestDecoderWaits gives a decoder packets that nothing takes the pictures
// of: Decode waits rather than decode them all, and Close, or another
// picture taken, has it go on.
func TestDecoderWaits(t *testing.T) {
	c, pkts := loadPackets(t, "h264")
	d := openDecoder(t, c)
	errs := feed(d, slices.Concat(pkts, pkts, pkts, pkts, pkts, pkts, pkts, pkts))
	wait.Until(t, "pictures ready", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return len(d.ready) >= decodedAhead || d.err != nil
	})
	p, err := d.Next()
	skipUnsupported(t, err)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-errs; !errors.Is(err, ErrClosed) {
		t.Errorf("Decode returned %v after Close, want ErrClosed", err)
	}
	if _, err := d.Next(); !errors.Is(err, ErrClosed) {
		t.Errorf("Next returned %v after Close, want ErrClosed", err)
	}
	// A picture taken before Close is the caller's.
	if s := shoot(t, p); s.frame != 0 {
		t.Errorf("the picture kept is frame %d, want 0", s.frame)
	}
}

// noHi10 says that the system does not decode 10-bit H.264, as
// VideoToolbox in software and the iOS simulator do not.
var noHi10 = runtime.GOOS == "ios"

// A stuckDecoder is a system's decoder whose decode returns once told to.
type stuckDecoder struct{ decoding, leave, closed chan struct{} }

func (s *stuckDecoder) decode(Packet) error {
	close(s.decoding)
	<-s.leave
	return nil
}
func (s *stuckDecoder) flush() error { return nil }
func (s *stuckDecoder) abort()       {}
func (s *stuckDecoder) close()       { close(s.closed) }

// TestDecoderCloseStuck checks that Close does not wait for a system that
// holds up a Decode, whose decoder is freed once it returns.
func TestDecoderCloseStuck(t *testing.T) {
	s := &stuckDecoder{make(chan struct{}), make(chan struct{}), make(chan struct{})}
	d := &Decoder{cfg: StreamConfig{Codec: AV1}, sys: s}
	d.cond.L = &d.mu
	d.record = []byte{0x81, 0, 0, 0}
	errs := make(chan error, 1)
	go func() { errs <- d.Decode(Packet{Data: []byte{0}, Key: true}) }()
	<-s.decoding
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Next(); !errors.Is(err, ErrClosed) {
		t.Errorf("Next returned %v after Close, want ErrClosed", err)
	}
	select {
	case <-s.closed:
		t.Error("Close freed the system's decoder under a Decode")
	default:
	}
	close(s.leave)
	if err := <-errs; !errors.Is(err, ErrClosed) {
		t.Errorf("Decode returned %v after Close, want ErrClosed", err)
	}
	<-s.closed
}

// TestDecoderCloseWakesNext closes a decoder that a Next waits on.
func TestDecoderCloseWakesNext(t *testing.T) {
	c, _ := loadPackets(t, "h264")
	d := openDecoder(t, c)
	errs := make(chan error, 1)
	go func() {
		_, err := d.Next()
		errs <- err
	}()
	d.Close()
	if err := <-errs; !errors.Is(err, ErrClosed) {
		t.Errorf("Next returned %v, want ErrClosed", err)
	}
}

func TestNewDecoderRefuses(t *testing.T) {
	c, _ := loadPackets(t, "h264")
	if _, err := NewDecoder(StreamConfig{Codec: "theo"}); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("a codec of no name gave %v, want errors.ErrUnsupported", err)
	}
	for _, rec := range [][]byte{nil, {1}, c.Config[:9]} {
		if _, err := NewDecoder(StreamConfig{Codec: H264, Config: rec}); err == nil {
			t.Errorf("a record of %d bytes gave no error", len(rec))
		}
	}
}

// TestDecoderShows shows a decoder's pictures in a bitmap.
func TestDecoderShows(t *testing.T) {
	c, pkts := loadPackets(t, "h264")
	d := openDecoder(t, c)
	errs := feed(d, pkts)
	b := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	for n := range packetFrames {
		p, err := d.Next()
		skipUnsupported(t, err)
		if err != nil {
			t.Fatal(err)
		}
		b.UpdatePicture(p.VideoPicture())
		p.Release() // the bitmap goes on showing it
		if w, h := ui.ImageSize(b); int(w) != c.Width || int(h) != c.Height {
			t.Fatalf("the bitmap is %v×%v, want %d×%d", w, h, c.Width, c.Height)
		}
		if s := (&Picture{Width: c.Width, Height: c.Height, pic: p.pic}); shoot(t, s).frame != n {
			t.Fatalf("picture %d no longer shows once released", n)
		}
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
}
