// Package remux shows a Matroska or WebM file as an MP4 file, for a system
// that decodes what is in it and does not read its container, as
// AVFoundation: the same frames, not decoded, behind an MP4 header made
// from an index of them.
//
// The file is read once from end to end, but its frames, for the index:
// where each is, its time, whether it is a keyframe. The header says those
// in an MP4's tables, and after it come the frames in the order the file
// has them, read from it as they are asked for. So the header and the
// index, some 40 bytes a frame, are all that is held in memory, whatever
// the file's size: 14 MB for a film of two hours.
//
// It takes one track of pictures, and one of sound that the system
// decodes. Matroska keeps the configuration of most codecs as MP4 does; and
// it keeps the times frames show at, not those they decode at, which are
// the same times in order.
package remux

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
)

// ErrFormat is a file that is not as its container has it, or has no
// pictures to show. A source's own errors are returned as they are.
var ErrFormat = errors.New("the file cannot be read")

// File is a file shown as an MP4 file.
type File struct {
	src  io.ReaderAt
	head []byte // to the first frame
	size int64
	// strips are what the frames of each track miss at their start.
	strips  [2][]byte
	samples []sample
	// starts are where every stride-th sample starts, from the head's end.
	starts []int64
}

// sample is a frame in the MP4 file, after the one before it: in the
// source at off, size bytes with what it misses.
type sample struct {
	off   int64
	size  uint32
	track uint8
}

const stride = 256

// Matroska reads a Matroska or WebM file of size bytes, which it reads on
// from as the MP4 file is read. canceled is asked now and then whether to
// give up.
func Matroska(src io.ReaderAt, size int64, canceled func() bool) (*File, error) {
	m, err := readMatroska(src, size, canceled)
	if err != nil {
		return nil, err
	}
	var video *mkvTrack
	var sounds []*mkvTrack
	for _, t := range m.tracks {
		switch {
		case t.kind == typeVideo && t.opaque != "" && video == nil:
			err = fmt.Errorf("%w: its pictures are %s", ErrFormat, t.opaque)
		case t.disabled || len(t.frames) == 0:
		case t.kind == typeVideo && video == nil:
			video = t
		case t.kind == typeAudio:
			sounds = append(sounds, t)
		}
	}
	if video == nil {
		if err == nil {
			err = fmt.Errorf("%w: it has no pictures", ErrFormat)
		}
		return nil, err
	}
	f := &File{src: src}
	pictures, err := f.pictures(m, video)
	if err != nil {
		return nil, err
	}
	tracks := []*mp4Track{pictures}
	// The sound the file is played with unless told otherwise, or else
	// another the system decodes.
	slices.SortStableFunc(sounds, func(a, b *mkvTrack) int { return int(b2u(a.secondary)) - int(b2u(b.secondary)) })
	for _, t := range sounds {
		if s, err := f.sound(m, t); err != nil {
			return nil, err
		} else if s != nil {
			tracks = append(tracks, s)
			break
		}
	}
	f.write(tracks)
	return f, nil
}

// Size is the MP4 file's size.
func (f *File) Size() int64 { return f.size }

// ReadAt reads the MP4 file: its head, then frames from the source.
func (f *File) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("remux: a negative offset")
	}
	n := 0
	if off < int64(len(f.head)) {
		n = copy(p, f.head[off:])
	}
	at := off + int64(n) - int64(len(f.head)) // in the frames
	if n == len(p) {
		return n, nil
	}
	i := max(sort.Search(len(f.starts), func(i int) bool { return f.starts[i] > at })-1, 0)
	start := int64(0)
	if len(f.starts) > 0 {
		start = f.starts[i]
	}
	for i *= stride; i < len(f.samples) && n < len(p); i++ {
		s := &f.samples[i]
		if skip := at - start; skip < int64(s.size) {
			strip := f.strips[s.track]
			if skip < int64(len(strip)) {
				k := copy(p[n:], strip[skip:])
				n, at, skip = n+k, at+int64(k), skip+int64(k)
			}
			if k := min(int64(len(p)-n), int64(s.size)-skip); k > 0 {
				if err := full(f.src, p[n:n+int(k)], s.off+skip-int64(len(strip))); err != nil {
					return n, err
				}
				n, at = n+int(k), at+k
			}
		}
		start += int64(s.size)
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// mp4Track is a track of the MP4 file.
type mp4Track struct {
	handler string // "vide" or "soun"
	entry   []byte
	w, h    int // shown at
	scale   uint32
	frames  []frame
	strip   []byte
	// durations are how long each frame lasts, in the track's timescale,
	// and offsets, for pictures that decode in another order than they
	// show in, how long after it decodes each shows.
	durations []uint32
	offsets   []int32
	// start is when the track starts, in ns from the file's zero, and it
	// plays from delay units into its media, for length of them.
	start         int64
	delay, length int64
	roll          int // sound's
}

// first returns the first n bytes of a track, with what its frames miss.
func (f *File) first(t *mkvTrack, n int) ([]byte, error) {
	b := make([]byte, min(int(t.frames[0].size), n))
	err := full(f.src, b, t.frames[0].off)
	return t.whole(b), err
}

func (f *File) pictures(m *mkv, t *mkvTrack) (*mp4Track, error) {
	first, err := f.first(t, 64)
	if err != nil {
		return nil, err
	}
	entry, err := videoEntry(t, first)
	if err != nil {
		return nil, err
	}
	w, h := t.display()
	p := &mp4Track{handler: "vide", entry: entry, w: w, h: h, scale: uint32(1e9 / m.scale), frames: t.frames, strip: t.strip}
	// A block is a picture, but for a few that hold several.
	tick := max(t.frameDuration/m.scale, 1)
	for i := range t.frames {
		t.frames[i].time += int64(t.frames[i].lace) * tick
	}
	// Pictures decode in the file's order, and each shows once those
	// before it decoded: the times to decode them at are the times they
	// show at, sorted, and a picture shows before, at, or after its own.
	shows := make([]int64, len(t.frames))
	for i, fr := range t.frames {
		shows[i] = fr.time
	}
	slices.Sort(shows)
	p.durations = make([]uint32, len(shows))
	reordered := false
	for i := range shows {
		if i > 0 {
			p.durations[i-1] = uint32(min(shows[i]-shows[i-1], math.MaxInt32))
		}
		reordered = reordered || shows[i] != t.frames[i].time
	}
	last := len(shows) - 1
	switch fr := t.frames[last]; {
	case fr.duration > 0:
		p.durations[last] = uint32(fr.duration)
	case t.frameDuration >= m.scale:
		p.durations[last] = uint32(min((t.frameDuration+m.scale/2)/m.scale, math.MaxInt32))
	case last > 0:
		p.durations[last] = p.durations[last-1]
	}
	p.durations[last] = max(p.durations[last], 1)
	if reordered {
		p.offsets = make([]int32, len(shows))
		for i, fr := range t.frames {
			p.offsets[i] = int32(max(min(fr.time-shows[i], math.MaxInt32), math.MinInt32))
		}
	}
	p.start = shows[0]*m.scale - t.delay
	for _, d := range p.durations {
		p.length += int64(d)
	}
	return p, nil
}

// sound is a track of sound, or nil for one the system does not decode.
func (f *File) sound(m *mkv, t *mkvTrack) (*mp4Track, error) {
	first, err := f.first(t, 8<<10)
	if err != nil {
		return nil, err
	}
	s, ok := soundOf(t, first)
	if !ok {
		return nil, nil
	}
	p := &mp4Track{handler: "soun", entry: s.entry, scale: uint32(s.rate), frames: t.frames, strip: t.strip, delay: int64(s.delay), roll: s.roll}
	p.durations = make([]uint32, len(t.frames))
	// A sound lasts as its samples do. Its blocks' times, rounded to the
	// file's ticks, tell where it breaks off: where one starts later than
	// what came before it lasted, by more than a frame and 40 ms.
	units := func(ticks int64) int64 {
		return int64(math.Round(float64(ticks) * float64(m.scale) / 1e9 * float64(s.rate)))
	}
	start, now := t.frames[0].time, int64(0)
	for i, fr := range t.frames {
		n := s.samples
		if fr.samples > 0 {
			n = int(fr.samples)
		}
		if gap := units(fr.time-start) - now; i > 0 && fr.lace == 0 && gap > int64(n)+int64(s.rate)/25 && gap < math.MaxInt32 {
			p.durations[i-1] += uint32(gap)
			now += gap
		}
		p.durations[i] = uint32(n)
		now += int64(n)
	}
	discard := int64(t.frames[len(t.frames)-1].discard) * int64(s.rate) / 1e9
	p.start = start * m.scale
	p.length = max(now-p.delay-discard, 0)
	return p, nil
}

// write makes the head of the file, and lays its frames out after it, in
// the order the source has them.
func (f *File) write(tracks []*mp4Track) {
	zero := tracks[0].start
	total := 0
	for k, t := range tracks {
		zero = min(zero, t.start)
		total += len(t.frames)
		f.strips[k] = t.strip
	}
	// The frames of both tracks, as they come, and those of one that come
	// together as a chunk.
	type chunk struct {
		at int64
		n  uint32
	}
	chunks := make([][]chunk, len(tracks))
	f.samples = make([]sample, 0, total)
	var next [2]int
	var size int64
	for len(f.samples) < total {
		k := 0
		if len(tracks) > 1 && (next[0] == len(tracks[0].frames) || next[1] < len(tracks[1].frames) && tracks[1].frames[next[1]].off < tracks[0].frames[next[0]].off) {
			k = 1
		}
		fr := &tracks[k].frames[next[k]]
		next[k]++
		if i := len(f.samples); i%stride == 0 {
			f.starts = append(f.starts, size)
		}
		if i := len(f.samples); i == 0 || int(f.samples[i-1].track) != k {
			chunks[k] = append(chunks[k], chunk{at: size})
		}
		chunks[k][len(chunks[k])-1].n++
		n := fr.size + uint32(len(tracks[k].strip))
		f.samples = append(f.samples, sample{off: fr.off, size: n, track: uint8(k)})
		size += int64(n)
	}
	var most uint64 // the longest track, in the movie's timescale
	const movie = 1e6
	moov := func(data int64) []byte {
		var traks [][]byte
		for k, t := range tracks {
			var stco, stsc []byte
			big := size > math.MaxUint32-1<<30
			runs := uint32(0)
			for i, c := range chunks[k] {
				if big {
					stco = binary.BigEndian.AppendUint64(stco, uint64(data+c.at))
				} else {
					stco = binary.BigEndian.AppendUint32(stco, uint32(data+c.at))
				}
				if i == 0 || chunks[k][i-1].n != c.n {
					stsc = append(stsc, be(uint32(i+1), c.n, uint32(1))...)
					runs++
				}
			}
			offsets := box("stco", be(uint32(0), uint32(len(chunks[k]))), stco)
			if big {
				offsets = box("co64", be(uint32(0), uint32(len(chunks[k]))), stco)
			}
			units := func(n int64) uint64 { return uint64(math.Round(float64(n) / float64(t.scale) * movie)) }
			lead := uint64((t.start - zero) / 1000)
			length := units(t.length)
			most = max(most, lead+length)
			media := int64(0)
			for _, d := range t.durations {
				media += int64(d)
			}
			var edits [][]byte
			if lead > 0 {
				edits = append(edits, be(lead, int64(-1), uint32(1<<16)))
			}
			edits = append(edits, be(length, t.delay, uint32(1<<16)))
			minf := box("vmhd", be(uint32(1), uint64(0)))
			volume := uint16(0)
			if t.handler == "soun" {
				minf, volume = box("smhd", be(uint32(0), uint32(0))), 0x100
			}
			stbl := [][]byte{
				box("stsd", be(uint32(0), uint32(1)), t.entry),
				box("stts", pairs(t.durations)),
			}
			if t.offsets != nil {
				stbl = append(stbl, box("ctts", be(uint32(1<<24)), pairs(t.offsets)[4:]))
			}
			if t.handler == "vide" {
				stbl = append(stbl, box("stss", keys(t.frames)))
			}
			sizes := binary.BigEndian.AppendUint32(make([]byte, 8, 12+4*len(t.frames)), uint32(len(t.frames)))
			for _, fr := range t.frames {
				sizes = binary.BigEndian.AppendUint32(sizes, fr.size+uint32(len(t.strip)))
			}
			stbl = append(stbl, box("stsz", sizes), box("stsc", be(uint32(0), runs), stsc), offsets)
			if t.roll > 0 {
				stbl = append(stbl,
					box("sgpd", be(uint32(1<<24), "roll", uint32(2), uint32(1), uint16(-t.roll))),
					box("sbgp", be(uint32(0), "roll", uint32(1), uint32(len(t.frames)), uint32(1))))
			}
			traks = append(traks, box("trak",
				box("tkhd", be(uint32(1<<24|3), uint64(0), uint64(0), uint32(k+1), uint32(0), lead+length, uint64(0),
					uint16(0), uint16(0), volume, uint16(0), matrix(), uint32(t.w)<<16, uint32(t.h)<<16)),
				box("edts", box("elst", be(uint32(1<<24), uint32(len(edits))), slices.Concat(edits...))),
				box("mdia",
					box("mdhd", be(uint32(1<<24), uint64(0), uint64(0), t.scale, uint64(media), uint16(0x55c4), uint16(0))), // "und"
					box("hdlr", be(uint32(0), uint32(0), t.handler, make([]byte, 13))),
					box("minf", minf, box("dinf", box("dref", be(uint32(0), uint32(1)), box("url ", be(uint32(1))))), box("stbl", stbl...)),
				)))
		}
		head := box("mvhd", be(uint32(1<<24), uint64(0), uint64(0), uint32(movie), most, uint32(1<<16), uint16(0x100), make([]byte, 10), matrix(), make([]byte, 24), uint32(len(tracks)+1)))
		return box("moov", slices.Concat([][]byte{head}, traks)...)
	}
	ftyp := box("ftyp", be("isom", uint32(0x200), "isom", "iso2", "mp41", "mp42"))
	// The tables say where the frames are, after them: their size is the
	// same wherever that is.
	at := int64(len(ftyp)+len(moov(0))) + 16
	f.head = be(ftyp, moov(at), uint32(1), "mdat", uint64(size)+16)
	f.size = int64(len(f.head)) + size
}

func matrix() []byte {
	return be(uint32(1<<16), uint32(0), uint32(0), uint32(0), uint32(1<<16), uint32(0), uint32(0), uint32(0), uint32(1<<30))
}

// pairs is a table of how many samples in a row have each value, after its
// version and its number of entries.
func pairs[T cmp.Ordered](vs []T) []byte {
	b := make([]byte, 8)
	n := uint32(0)
	for i := 0; i < len(vs); n++ {
		j := i + 1
		for j < len(vs) && vs[j] == vs[i] {
			j++
		}
		b = binary.BigEndian.AppendUint32(b, uint32(j-i))
		switch v := any(vs[i]).(type) {
		case uint32:
			b = binary.BigEndian.AppendUint32(b, v)
		case int32:
			b = binary.BigEndian.AppendUint32(b, uint32(v))
		}
		i = j
	}
	binary.BigEndian.PutUint32(b[4:], n)
	return b
}

// keys is the table of the keyframes, counted from 1.
func keys(frames []frame) []byte {
	b := make([]byte, 8)
	n := uint32(0)
	for i, fr := range frames {
		if fr.key || i == 0 {
			b = binary.BigEndian.AppendUint32(b, uint32(i+1))
			n++
		}
	}
	binary.BigEndian.PutUint32(b[4:], n)
	return b
}
