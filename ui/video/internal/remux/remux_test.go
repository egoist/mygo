package remux

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"sync/atomic"
	"testing"
)

// el is an element of a Matroska file, of its parts: a []byte, a string, or
// a number.
func el(id uint32, parts ...any) []byte {
	var data []byte
	for _, p := range parts {
		switch p := p.(type) {
		case []byte:
			data = append(data, p...)
		case string:
			data = append(data, p...)
		case int:
			data = binary.BigEndian.AppendUint64(data, uint64(p))
		}
	}
	b := bytes.TrimLeft(binary.BigEndian.AppendUint32(nil, id), "\x00")
	b = append(b, 0x01) // a size of 8 bytes
	return append(append(b, binary.BigEndian.AppendUint64(nil, uint64(len(data)))[1:]...), data...)
}

const never = 0xff // of a size: unknown

// open is el, not saying its size.
func open(id uint32, parts ...any) []byte {
	b := el(id, parts...)
	n := len(bytes.TrimLeft(binary.BigEndian.AppendUint32(nil, id), "\x00"))
	copy(b[n:], []byte{0x01, never, never, never, never, never, never, never})
	return b
}

// avcPrivate is a configuration of H.264, which nothing here decodes.
var avcPrivate = []byte{1, 100, 0, 10, 0xff, 0xe1, 0, 1, 0x67, 1, 0, 1, 0x68}

func videoTrackEntry(more ...any) []byte {
	return el(idTrackEntry, append([]any{el(idTrackNumber, 1), el(idTrackType, typeVideo), el(idCodecID, "V_MPEG4/ISO/AVC"),
		el(idCodecPrivate, avcPrivate), el(idVideo, el(idPixelWidth, 64), el(idPixelHeight, 48))}, more...)...)
}

func aacTrackEntry(more ...any) []byte {
	return el(idTrackEntry, append([]any{el(idTrackNumber, 2), el(idTrackType, typeAudio), el(idCodecID, "A_AAC"),
		el(idCodecPrivate, []byte{0x11, 0x88}), el(idAudio, el(idChannels, 1))}, more...)...)
}

// block is a block's data: a track's, at a time after its cluster's.
func block(track byte, at int16, flags byte, data ...[]byte) []byte {
	return slices.Concat([]byte{0x80 | track, byte(at >> 8), byte(at), flags}, slices.Concat(data...))
}

const keyframe = 0x80

func matroska(parts ...any) []byte {
	return append(el(idEBML, el(0x4282, "matroska")), el(idSegment, parts...)...)
}

// movie is an MP4 file as its header says it is, read by its own means.
type movie struct {
	t     *testing.T
	b     []byte
	boxes map[string][]byte
	trak  []map[string][]byte
}

func parse(t *testing.T, f *File) *movie {
	t.Helper()
	b, err := io.ReadAll(io.NewSectionReader(f, 0, f.Size()+100))
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(b)) != f.Size() {
		t.Fatalf("read %d bytes of %d", len(b), f.Size())
	}
	m := &movie{t: t, b: b, boxes: map[string][]byte{}}
	m.walk(b, m.boxes)
	return m
}

func (m *movie) walk(b []byte, into map[string][]byte) {
	for len(b) > 0 {
		n, head := uint64(binary.BigEndian.Uint32(b)), 8
		if n == 1 {
			n, head = binary.BigEndian.Uint64(b[8:]), 16
		}
		kind, data := string(b[4:8]), b[head:n]
		into[kind] = data
		switch kind {
		case "trak":
			tr := map[string][]byte{}
			m.trak = append(m.trak, tr)
			m.walk(data, tr)
		case "moov", "mdia", "minf", "stbl", "edts":
			m.walk(data, into)
		}
		b = b[n:]
	}
}

// shown is a frame of a track: when it decodes and shows, in the track's
// timescale, and its bytes.
type shown struct {
	decode, show int64
	data         string
	key          bool
}

func (m *movie) frames(k int) []shown {
	be := binary.BigEndian
	t := m.trak[k]
	runs := func(b []byte) (vs []int64) {
		for b = b[8:]; len(b) > 0; b = b[8:] {
			for range be.Uint32(b) {
				vs = append(vs, int64(int32(be.Uint32(b[4:]))))
			}
		}
		return vs
	}
	durations, sizes := runs(t["stts"]), t["stsz"][12:]
	var offsets []int64
	if b := t["ctts"]; b != nil {
		offsets = runs(b)
	}
	keys := map[uint32]bool{}
	if b := t["stss"]; b != nil {
		for b = b[8:]; len(b) > 0; b = b[4:] {
			keys[be.Uint32(b)] = true
		}
	}
	var out []shown
	at, chunks, per := int64(0), t["stco"][8:], t["stsc"][8:]
	for c := uint32(1); len(chunks) > 0; c, chunks = c+1, chunks[4:] {
		for len(per) >= 24 && be.Uint32(per[12:]) <= c {
			per = per[12:]
		}
		p := be.Uint32(chunks)
		for range be.Uint32(per[4:]) {
			i := len(out)
			n := be.Uint32(sizes[4*i:])
			s := shown{decode: at, show: at, data: string(m.b[p : p+n]), key: keys[uint32(i+1)]}
			if offsets != nil {
				s.show += offsets[i]
			}
			out = append(out, s)
			p, at = p+n, at+durations[i]
		}
	}
	if len(out) != len(durations) || len(out) != len(sizes)/4 {
		m.t.Errorf("track %d: %d frames in chunks, %d times, %d sizes", k, len(out), len(durations), len(sizes)/4)
	}
	return out
}

// edits are a track's, as "length@media".
func (m *movie) edits(k int) string {
	s := ""
	for b := m.trak[k]["elst"][8:]; len(b) > 0; b = b[20:] {
		s += fmt.Sprintf(" %d@%d", binary.BigEndian.Uint64(b), int64(binary.BigEndian.Uint64(b[8:])))
	}
	return s
}

func remuxed(t *testing.T, b []byte) *File {
	t.Helper()
	f, err := Matroska(bytes.NewReader(b), int64(len(b)), func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func datas(fs []shown) (s []string) {
	for _, f := range fs {
		s = append(s, f.data)
	}
	return s
}

// TestLacing checks that the frames a block holds several of come apart,
// each way Matroska laces them, and that sound lasts as its frames do,
// whatever the times of the blocks are rounded to.
func TestLacing(t *testing.T) {
	long := string(bytes.Repeat([]byte{'x'}, 700))
	b := matroska(el(idTracks, videoTrackEntry(), aacTrackEntry()), el(idCluster, el(idTimestamp, 0),
		el(idSimpleBlock, block(1, 0, keyframe, []byte("picture"))),
		el(idSimpleBlock, block(2, 0, 1<<1, []byte{2, 3, 0xff, 0xff, 190}, []byte("abc"+long+"de"))),                                               // Xiph's
		el(idSimpleBlock, block(2, 64, 2<<1, []byte{1}, []byte("fghi"))),                                                                           // of one size
		el(idSimpleBlock, block(2, 107, 3<<1, []byte{3, 0x82, 0xff, 0xff}, []byte("jk"+"lm"))),                                                     // damaged
		el(idBlockGroup, el(idBlock, block(2, 107, 3<<1, []byte{3, 0x83, 0xbe, 0x62, 0xb7}, []byte("jkl"+"mn"), []byte(long[:698]), []byte("o")))), // EBML's
	))
	fs := parse(t, remuxed(t, b)).frames(1)
	want := []string{"abc", long, "de", "fg", "hi", "jkl", "mn", long[:698], "o"}
	if got := datas(fs); !slices.Equal(got, want) {
		t.Errorf("frames %.60q, want %.60q", got, want)
	}
	for i, f := range fs {
		if f.decode != int64(i)*1024 {
			t.Errorf("frame %d at %d, want %d", i, f.decode, i*1024)
		}
	}
}

// TestStripped checks that frames get back the bytes that their track says
// all of them start with, and that a track compressed another way fails.
func TestStripped(t *testing.T) {
	encodings := func(algo int, settings string) []byte {
		return el(idContentEncodings, el(idContentEncoding, el(idCompression, el(idCompAlgo, algo), el(idCompSettings, settings))))
	}
	file := func(encodings []byte) []byte {
		return matroska(el(idTracks, videoTrackEntry(encodings)), el(idCluster, el(idTimestamp, 0),
			el(idSimpleBlock, block(1, 0, keyframe, []byte("one"))), el(idSimpleBlock, block(1, 40, 0, []byte("two")))))
	}
	f := remuxed(t, file(encodings(3, "\x00\x01")))
	if got, want := datas(parse(t, f).frames(0)), []string{"\x00\x01one", "\x00\x01two"}; !slices.Equal(got, want) {
		t.Errorf("frames %q, want %q", got, want)
	}
	b := file(encodings(0, "")) // zlib
	if _, err := Matroska(bytes.NewReader(b), int64(len(b)), func() bool { return false }); !errors.Is(err, ErrFormat) {
		t.Errorf("compressed with zlib: %v, want ErrFormat", err)
	}
}

// TestReordered checks that pictures that decode in another order than they
// show in, across an open GOP too, decode in time, and show when the file
// says.
func TestReordered(t *testing.T) {
	times := []int16{0, 120, 40, 80, 240, 160, 200, 280} // the frame at 240 is a keyframe
	var blocks []any
	for _, at := range times {
		flags := byte(0)
		if at == 0 || at == 240 {
			flags = keyframe
		}
		blocks = append(blocks, el(idSimpleBlock, block(1, at, flags, fmt.Append(nil, at))))
	}
	m := parse(t, remuxed(t, matroska(el(idTracks, videoTrackEntry(el(idDefaultDuration, 40_000_000))), el(idCluster, append([]any{el(idTimestamp, 5000)}, blocks...)...))))
	last := int64(-1)
	for i, f := range m.frames(0) {
		if f.show != int64(times[i]) || f.data != fmt.Sprint(times[i]) || f.key != (f.show == 0 || f.show == 240) {
			t.Errorf("frame %d is %q, key %v, at %d, want %d", i, f.data, f.key, f.show, times[i])
		}
		if f.decode <= last {
			t.Errorf("frame %d decodes at %d, after one at %d", i, f.decode, last)
		}
		last = f.decode
	}
	if got, want := m.edits(0), " 320000@0"; got != want { // 8 frames of 40 ms, the last by DefaultDuration
		t.Errorf("edits%s, want%s", got, want)
	}
}

// TestEdits checks that a codec's delay is not heard, nor what the file
// says to discard at its end, and that a track starts when the file has it,
// the first at 0.
func TestEdits(t *testing.T) {
	b := matroska(el(idTracks, videoTrackEntry(), aacTrackEntry(el(idCodecDelay, 21_333_333))), el(idCluster, el(idTimestamp, 1000),
		el(idSimpleBlock, block(2, 0, 0, []byte("a"))),
		el(idSimpleBlock, block(2, 21, 0, []byte("b"))),
		el(idBlockGroup, el(idBlock, block(1, 500, 0, []byte("p"))), el(idBlockDuration, 100)),
		// 3 s without sound, and then one frame, of which 10 ms are not to
		// be heard.
		el(idBlockGroup, el(idBlock, block(2, 3043, 0, []byte("c"))), el(idDiscardPadding, 10_000_000)),
	))
	m := parse(t, remuxed(t, b))
	if got, want := m.edits(0), " 500000@-1 100000@0"; got != want {
		t.Errorf("pictures' edits%s, want%s", got, want)
	}
	if got, want := m.edits(1), " 3033000@1024"; got != want { // 3043 ms, and a frame, less a frame and 10 ms
		t.Errorf("sound's edits%s, want%s", got, want)
	}
	if fs := m.frames(1); fs[1].decode != 1024 || fs[2].decode != 3043*48 {
		t.Errorf("sound at %d and %d, want 1024 and %d", fs[1].decode, fs[2].decode, 3043*48)
	}
	if m.trak[1]["sgpd"] == nil {
		t.Error("AAC without a roll group, whose delay AVFoundation takes for another")
	}
}

// TestSound checks which sound a file plays with: its default, or, if the
// system decodes none of that codec, another.
func TestSound(t *testing.T) {
	other := func(number int, codec string, more ...any) []byte {
		return el(idTrackEntry, append([]any{el(idTrackNumber, number), el(idTrackType, typeAudio), el(idCodecID, codec),
			el(idCodecPrivate, []byte{0x11, 0x88}), el(idAudio, el(idChannels, 1))}, more...)...)
	}
	for _, c := range []struct {
		name   string
		tracks [][]byte
		want   string // the frame's bytes, or none
	}{
		{"the first", [][]byte{other(2, "A_AAC"), other(3, "A_AAC")}, "2"},
		{"the default", [][]byte{other(2, "A_AAC", el(idFlagDefault, 0)), other(3, "A_AAC")}, "3"},
		{"one it decodes", [][]byte{other(2, "A_DTS"), other(3, "A_AAC", el(idFlagDefault, 0))}, "3"},
		{"none", [][]byte{other(2, "A_VORBIS"), other(3, "A_DTS")}, ""},
	} {
		b := matroska(el(idTracks, videoTrackEntry(), c.tracks[0], c.tracks[1]), el(idCluster, el(idTimestamp, 0),
			el(idSimpleBlock, block(1, 0, keyframe, []byte("p"))),
			el(idSimpleBlock, block(2, 0, 0, []byte("2"))), el(idSimpleBlock, block(3, 0, 0, []byte("3")))))
		m, got := parse(t, remuxed(t, b)), ""
		if len(m.trak) > 1 {
			got = m.frames(1)[0].data
		}
		if got != c.want {
			t.Errorf("%s: plays track %q, want %q", c.name, got, c.want)
		}
	}
}

// long is a file of n clusters, each a picture and sound, with an index of
// them, which off puts wrong.
func long(n, off int) []byte {
	var clusters []byte
	var points []any
	r := rand.New(rand.NewPCG(1, 2))
	tracks := el(idTracks, videoTrackEntry(), aacTrackEntry())
	seek := func(at int) []byte {
		return el(idSeekHead, el(idSeek, el(idSeekID, []byte{0x1c, 0x53, 0xbb, 0x6b}), el(idSeekPosition, at)))
	}
	start := len(seek(0)) + len(tracks)
	for i := range n {
		points = append(points, el(0xbb, el(idCueTrackPositions, el(idCueClusterPosition, start+len(clusters)+off))))
		picture := bytes.Repeat([]byte{byte(i)}, 1000+r.IntN(9000))
		clusters = append(clusters, el(idCluster, el(idTimestamp, i*40), el(idSimpleBlock, block(1, 0, keyframe, picture)),
			el(idSimpleBlock, block(2, 0, 2<<1, []byte{1}, fmt.Appendf(nil, "%04da%04db", i, i))))...)
	}
	return matroska(seek(start+len(clusters)), tracks, clusters, el(idCues, points...))
}

// counted counts the bytes read of a file.
type counted struct {
	*bytes.Reader
	n atomic.Int64
}

func (c *counted) ReadAt(p []byte, off int64) (int, error) {
	c.n.Add(int64(len(p)))
	return c.Reader.ReadAt(p, off)
}

// TestIndex checks that a file is the same read from several places at
// once, by its own index, and from first to last, as one whose index is
// wrong; and that what is held in memory is small beside it.
func TestIndex(t *testing.T) {
	good, bad := long(500, 0), long(500, 3)
	src := &counted{Reader: bytes.NewReader(good)}
	f, err := Matroska(src, int64(len(good)), func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, f)
	pictures, sound := m.frames(0), m.frames(1)
	if len(pictures) != 500 || len(sound) != 1000 {
		t.Fatalf("%d pictures and %d frames of sound, want 500 and 1000", len(pictures), len(sound))
	}
	for i, p := range pictures {
		if p.data[0] != byte(i) || p.show != int64(i*40) || sound[2*i+1].data != fmt.Sprintf("%04db", i) {
			t.Fatalf("picture %d is of %d, at %d, with sound %q", i, p.data[0], p.show, sound[2*i+1].data)
		}
	}
	if !bytes.Equal(m.b, parse(t, remuxed(t, bad)).b) {
		t.Error("a file whose index is wrong comes out another")
	}
	if n := len(f.head) + 16*len(f.samples); n > 40*1500 {
		t.Errorf("%d bytes held for 1500 frames", n)
	}

	// Parts of the file are as the whole is.
	r := rand.New(rand.NewPCG(3, 4))
	for range 2000 {
		off := r.Int64N(f.Size())
		p := make([]byte, r.IntN(20000))
		n, err := f.ReadAt(p, off)
		if want := m.b[off:min(off+int64(len(p)), f.Size())]; !bytes.Equal(p[:n], want) || (n < len(p)) != (err == io.EOF) {
			t.Fatalf("%d bytes at %d: read %d, %v", len(p), off, n, err)
		}
	}
}

// TestIndexSkipsFrames checks that the index of a file is made without
// reading its frames.
func TestIndexSkipsFrames(t *testing.T) {
	big := make([]byte, 1<<20)
	var clusters []any
	clusters = append(clusters, el(idTracks, videoTrackEntry()))
	for i := range 20 {
		clusters = append(clusters, el(idCluster, el(idTimestamp, i*40), el(idSimpleBlock, block(1, 0, keyframe, big))))
	}
	b := matroska(clusters...)
	src := &counted{Reader: bytes.NewReader(b)}
	if _, err := Matroska(src, int64(len(b)), func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if n := src.n.Load(); n > int64(len(b)/50) {
		t.Errorf("read %d bytes of %d for the index", n, len(b))
	}
}

// TestUnfinished checks that a file written as it was recorded, whose
// elements do not say their sizes, plays, and so does what is there of one
// cut off anywhere.
func TestUnfinished(t *testing.T) {
	var clusters []any
	for i := range 3 {
		clusters = append(clusters, open(idCluster, el(idTimestamp, i*40), el(idSimpleBlock, block(1, 0, keyframe, fmt.Append(nil, "frame ", i)))))
	}
	b := append(el(idEBML), open(idSegment, append([]any{el(idTracks, videoTrackEntry())}, clusters...)...)...)
	want := []string{"frame 0", "frame 1", "frame 2"}
	if got := datas(parse(t, remuxed(t, b)).frames(0)); !slices.Equal(got, want) {
		t.Errorf("frames %q, want %q", got, want)
	}
	most := 0
	for n := range b {
		f, err := Matroska(bytes.NewReader(b[:n]), int64(n), func() bool { return false })
		if err != nil {
			if !errors.Is(err, ErrFormat) {
				t.Fatalf("cut off at %d: %v", n, err)
			}
			continue
		}
		got := datas(parse(t, f).frames(0))
		if !slices.Equal(got, want[:len(got)]) || len(got) < most {
			t.Fatalf("cut off at %d: frames %q", n, got)
		}
		most = len(got)
	}
	if most != 2 {
		t.Errorf("cut off before its last byte: %d frames, want 2", most)
	}
}

func TestFailures(t *testing.T) {
	audio := el(idTracks, aacTrackEntry())
	cluster := el(idCluster, el(idTimestamp, 0), el(idSimpleBlock, block(1, 0, keyframe, []byte("p"))), el(idSimpleBlock, block(2, 0, 0, []byte("a"))))
	for _, c := range []struct {
		name  string
		file  []byte
		codec string // of a CodecError, or ErrFormat
	}{
		{"text", []byte("not a video"), ""},
		{"sound alone", matroska(audio, cluster), ""},
		{"no frames", matroska(el(idTracks, videoTrackEntry())), ""},
		{"Theora", matroska(el(idTracks, el(idTrackEntry, el(idTrackNumber, 1), el(idTrackType, typeVideo), el(idCodecID, "V_THEORA"))), cluster), "V_THEORA"},
		{"H.264 without its configuration", matroska(el(idTracks, el(idTrackEntry, el(idTrackNumber, 1), el(idTrackType, typeVideo), el(idCodecID, "V_MPEG4/ISO/AVC"))), cluster), "avc1"},
	} {
		_, err := Matroska(bytes.NewReader(c.file), int64(len(c.file)), func() bool { return false })
		if codec, ok := errors.AsType[*CodecError](err); ok != (c.codec != "") || ok && codec.Codec != c.codec || !ok && !errors.Is(err, ErrFormat) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	b := long(20, 0)
	if _, err := Matroska(bytes.NewReader(b), int64(len(b)), func() bool { return true }); err == nil || errors.Is(err, ErrFormat) {
		t.Errorf("canceled: %v", err)
	}
}

// TestDamaged checks that a file with any of its bytes wrong is read, or
// refused, and no more.
func TestDamaged(t *testing.T) {
	b := long(20, 0)[:4000]
	for i := range b {
		for _, x := range []byte{0x01, 0x80, 0xff} {
			b[i] ^= x
			if f, err := Matroska(bytes.NewReader(b), int64(len(b)), func() bool { return false }); err == nil {
				if n, err := io.Copy(io.Discard, io.NewSectionReader(f, 0, f.Size())); err != nil || n != f.Size() {
					t.Fatalf("byte %d ^ %#x: read %d of %d: %v", i, x, n, f.Size(), err)
				}
			}
			b[i] ^= x
		}
	}
}
