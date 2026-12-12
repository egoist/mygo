//go:build windows && (amd64 || arm64)

package video

import (
	"encoding/binary"
	"io"
	"os"
	"sort"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo/ui"
)

// Keyframes on Windows: for MP4/MOV files, the sync sample table (stss)
// inside moov gives every keyframe's timestamp in under a millisecond
// without reading video payload bytes; for other containers (MKV, WMV,
// WebM, fragmented MP4), a compressed IMFSourceReader scans packet
// headers for MFSampleExtension_CleanPoint. A dedicated low-latency
// hardware-accelerated IMFSourceReader seeks directly to each keyframe
// and decodes only that picture, leaving r.reader untouched so r.Frame
// continues from where it was afterwards.
func (r *mfReader) keyframes(dw, dh int, fn func(*ui.YUVImage, time.Duration) bool) error {
	defer comThread()()

	// Dedicated low-latency decoded reader so r.reader's state is untouched.
	// Decoded at native size and downsampled directly in copySample (avoiding
	// XVP color-range clamping and rotated-stream artifacts).
	dec, err := r.openKeyframeDecoder()
	if err != nil {
		return err
	}
	defer func() {
		dec.drop()
		free(&dec.reader)
	}()

	originTicks := int64(r.origin / 100)

	decodeAt := func(rawTS int64, emitted int) (*ui.YUVImage, time.Duration, error) {
		if emitted > 0 || rawTS > originTicks+1000 {
			pv := propVariant{vt: vtI8, val: rawTS}
			if hr := call(dec.reader, readerSetCurrentPosition, uintptr(unsafe.Pointer(&guidNull)), uintptr(unsafe.Pointer(&pv))); failed(hr) {
				return nil, 0, hrError("the system cannot seek in the video", hr)
			}
		}
		img, decTS, err := dec.readKeyframeAt(rawTS, dw, dh)
		if err != nil || img == nil {
			return nil, 0, err
		}
		at := max(0, time.Duration(decTS)*100-r.origin)
		return img, at, nil
	}

	// Fast path: MP4/MOV moov/stss index gives every keyframe timestamp
	// without reading compressed payload bytes from disk.
	if keys, ok := mp4Keyframes(r.path); ok && len(keys) > 0 {
		for i, k := range keys {
			rawTS := int64((k + r.origin) / 100)
			img, at, err := decodeAt(rawTS, i)
			if err != nil {
				return err
			}
			if img == nil {
				continue
			}
			if !fn(img, at) {
				return nil
			}
		}
		return nil
	}

	// General path: compressed IMFSourceReader scanning CleanPoint flags.
	url, err := syscall.UTF16PtrFromString(r.path)
	if err != nil {
		return err
	}
	var src uintptr
	if hr, _, _ := procMFCreateSourceReaderFromURL.Call(uintptr(unsafe.Pointer(url)), 0, uintptr(unsafe.Pointer(&src))); failed(hr) {
		return hrError("cannot open "+r.path, hr)
	}
	defer free(&src)
	call(src, readerSetStreamSelection, mfAllStreams, 0)
	if hr := call(src, readerSetStreamSelection, mfFirstVideoStream, 1); failed(hr) {
		return hrError("no video track in "+r.path, hr)
	}

	var haveLast bool
	var lastRawTS int64
	emitted := 0

	for {
		var stream, flags uint32
		var rawTS int64
		var pkt uintptr
		if hr := call(src, readerReadSample, mfFirstVideoStream, 0, uintptr(unsafe.Pointer(&stream)), uintptr(unsafe.Pointer(&flags)), uintptr(unsafe.Pointer(&rawTS)), uintptr(unsafe.Pointer(&pkt))); failed(hr) || flags&mfReaderError != 0 {
			return hrError("cannot read the video", hr)
		}
		if flags&mfReaderEndOfStream != 0 && pkt == 0 {
			break
		}
		if pkt == 0 {
			continue
		}
		var clean uint32
		hrClean := call(pkt, attrGetUINT32, uintptr(unsafe.Pointer(&mfSampleExtensionCleanPoint)), uintptr(unsafe.Pointer(&clean)))
		free(&pkt)
		if failed(hrClean) || clean == 0 {
			continue
		}
		if haveLast && rawTS <= lastRawTS {
			continue
		}
		img, at, err := decodeAt(rawTS, emitted)
		if err != nil {
			return err
		}
		if img == nil {
			continue
		}
		haveLast = true
		lastRawTS = rawTS
		emitted++
		if !fn(img, at) {
			return nil
		}
	}

	// Fallback if a container never tagged samples with CleanPoint.
	if emitted == 0 {
		for at := time.Duration(0); at < r.inf.duration; at += KeyframeSpacing {
			target := int64((at + r.origin) / 100)
			img, gotAt, err := decodeAt(target, emitted)
			if err != nil {
				return err
			}
			if img == nil {
				continue
			}
			emitted++
			if !fn(img, gotAt) {
				return nil
			}
		}
	}
	return nil
}

// openKeyframeDecoder opens a dedicated low-latency hardware-accelerated
// MF reader for keyframe decoding at native size.
func (r *mfReader) openKeyframeDecoder() (*mfReader, error) {
	sr, err := openSourceReader(r.path, true, false, true)
	if err != nil {
		return nil, err
	}
	dec := &mfReader{
		path:     r.path,
		reader:   sr,
		inf:      r.inf,
		origin:   r.origin,
		decoding: true,
	}
	call(dec.reader, readerSetStreamSelection, mfAllStreams, 0)
	if hr := call(dec.reader, readerSetStreamSelection, mfFirstVideoStream, 1); failed(hr) {
		free(&dec.reader)
		return nil, hrError("no video track in "+r.path, hr)
	}
	if err := dec.output(r.inf.w, r.inf.h); err != nil {
		free(&dec.reader)
		return nil, err
	}
	return dec, nil
}

// readKeyframeAt reads from dec until the decoded sample at or after
// targetTS (within 100 µs) arrives—on the first ReadSample for closed-GOP
// IDR frames—and copies it directly at dw×dh.
func (r *mfReader) readKeyframeAt(targetTS int64, dw, dh int) (*ui.YUVImage, int64, error) {
	var best uintptr
	var bestTS int64
	defer free(&best)

	for {
		var stream, flags uint32
		var ts int64
		var sample uintptr
		if hr := call(r.reader, readerReadSample, mfFirstVideoStream, 0, uintptr(unsafe.Pointer(&stream)), uintptr(unsafe.Pointer(&flags)), uintptr(unsafe.Pointer(&ts)), uintptr(unsafe.Pointer(&sample))); failed(hr) || flags&mfReaderError != 0 {
			return nil, 0, hrError("the system cannot decode the video", hr)
		}
		if flags&mfReaderCurrentMediaTypeChanged != 0 {
			r.readOutputInfo()
		}
		if flags&mfReaderEndOfStream != 0 && sample == 0 {
			break
		}
		if sample == 0 {
			continue
		}
		free(&best)
		best, bestTS = sample, ts
		if ts+1000 >= targetTS {
			break
		}
	}
	if best == 0 {
		return nil, 0, nil
	}
	img, err := r.copySample(best, dw, dh)
	if err != nil {
		return nil, 0, err
	}
	return img, bestTS, nil
}

// mp4Keyframes parses an MP4/QuickTime file's moov atom to extract the
// presentation timestamps (relative to the first picture) of all video
// keyframes without reading mdat payload bytes. Returns (nil, false) for
// non-MP4 files, fragmented MP4s, multi-segment edit lists, or tracks
// without an explicit stss table so callers fall back to Media Foundation.
func mp4Keyframes(path string) ([]time.Duration, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() < 16 {
		return nil, false
	}
	fileSize := st.Size()

	// Locate top-level moov without reading mdat.
	var hdr [16]byte
	var moovOff, moovSize int64
	seenFtyp := false
	for off := int64(0); off+8 <= fileSize; {
		if _, err := f.ReadAt(hdr[:8], off); err != nil {
			return nil, false
		}
		sz := int64(binary.BigEndian.Uint32(hdr[0:4]))
		typ := string(hdr[4:8])
		hdrLen := int64(8)
		if sz == 1 {
			if off+16 > fileSize {
				return nil, false
			}
			if _, err := f.ReadAt(hdr[8:16], off+8); err != nil {
				return nil, false
			}
			sz = int64(binary.BigEndian.Uint64(hdr[8:16]))
			hdrLen = 16
		} else if sz == 0 {
			sz = fileSize - off
		}
		if sz < hdrLen || off+sz > fileSize {
			return nil, false
		}
		if typ == "ftyp" || typ == "moov" || typ == "wide" || typ == "mdat" || typ == "free" {
			seenFtyp = true
		} else if off == 0 {
			return nil, false
		}
		if typ == "moov" {
			moovOff = off + hdrLen
			moovSize = sz - hdrLen
			break
		}
		off += sz
	}
	if !seenFtyp || moovSize <= 0 || moovSize > 64<<20 {
		return nil, false
	}
	moov := make([]byte, moovSize)
	if _, err := io.ReadFull(io.NewSectionReader(f, moovOff, moovSize), moov); err != nil {
		return nil, false
	}

	// Fragmented MP4s store samples in moof boxes instead of moov/stbl.
	if mp4FindBox(moov, "mvex") != nil {
		return nil, false
	}

	var result []time.Duration
	ok := false
	mp4WalkBoxes(moov, func(typ string, body []byte) bool {
		if typ != "trak" {
			return true
		}
		// Reject complex or trimmed edit lists so Media Foundation handles them.
		var elstMediaTime int64 = -1
		if edts := mp4FindBox(body, "edts"); edts != nil {
			if elst := mp4FindBox(edts, "elst"); elst != nil {
				mt, simple := mp4SimpleElst(elst)
				if !simple {
					return false
				}
				elstMediaTime = mt
			}
		}
		mdia := mp4FindBox(body, "mdia")
		if mdia == nil {
			return true
		}
		hdlr := mp4FindBox(mdia, "hdlr")
		if len(hdlr) < 12 || string(hdlr[8:12]) != "vide" {
			return true
		}
		timescale := mp4Timescale(mp4FindBox(mdia, "mdhd"))
		if timescale == 0 {
			return false
		}
		minf := mp4FindBox(mdia, "minf")
		stbl := mp4FindBox(minf, "stbl")
		if stbl == nil {
			return false
		}
		stts := mp4FindBox(stbl, "stts")
		stss := mp4FindBox(stbl, "stss")
		if stts == nil || stss == nil {
			return false
		}
		keys, parsed := mp4ParseSyncTimes(stts, mp4FindBox(stbl, "ctts"), stss, timescale, elstMediaTime)
		if parsed {
			result, ok = keys, true
		}
		return false // stop at first video track
	})
	return result, ok
}

func mp4WalkBoxes(data []byte, fn func(typ string, body []byte) bool) {
	for off := 0; off+8 <= len(data); {
		sz := int64(binary.BigEndian.Uint32(data[off : off+4]))
		typ := string(data[off+4 : off+8])
		hdr := int64(8)
		if sz == 1 {
			if off+16 > len(data) {
				return
			}
			sz = int64(binary.BigEndian.Uint64(data[off+8 : off+16]))
			hdr = 16
		} else if sz == 0 {
			sz = int64(len(data) - off)
		}
		if sz < hdr || int64(off)+sz > int64(len(data)) {
			return
		}
		if !fn(typ, data[off+int(hdr):off+int(sz)]) {
			return
		}
		off += int(sz)
	}
}

func mp4FindBox(data []byte, want string) []byte {
	var found []byte
	mp4WalkBoxes(data, func(typ string, body []byte) bool {
		if typ == want {
			found = body
			return false
		}
		return true
	})
	return found
}

// mp4SimpleElst reports whether elst has at most one non-empty edit entry
// and returns its media_time (-1 when elst has no entries).
func mp4SimpleElst(elst []byte) (int64, bool) {
	if len(elst) < 8 {
		return 0, false
	}
	ver := elst[0]
	count := binary.BigEndian.Uint32(elst[4:8])
	if count == 0 {
		return -1, true
	}
	if count > 1 {
		return 0, false
	}
	if ver == 0 {
		if len(elst) < 20 {
			return 0, false
		}
		mediaTime := int32(binary.BigEndian.Uint32(elst[12:16]))
		return int64(mediaTime), mediaTime >= 0
	}
	if len(elst) < 28 {
		return 0, false
	}
	mediaTime := int64(binary.BigEndian.Uint64(elst[16:24]))
	return mediaTime, mediaTime >= 0
}

func mp4Timescale(mdhd []byte) uint32 {
	if len(mdhd) < 20 {
		return 0
	}
	if mdhd[0] == 1 {
		if len(mdhd) < 24 {
			return 0
		}
		return binary.BigEndian.Uint32(mdhd[20:24])
	}
	return binary.BigEndian.Uint32(mdhd[12:16])
}

func mp4ParseSyncTimes(stts, ctts, stss []byte, timescale uint32, elstMediaTime int64) ([]time.Duration, bool) {
	if len(stts) < 8 || len(stss) < 8 {
		return nil, false
	}
	stssCount := int(binary.BigEndian.Uint32(stss[4:8]))
	if stssCount == 0 || len(stss) < 8+stssCount*4 {
		return nil, false
	}
	syncIdx := make([]uint32, stssCount)
	for i := range stssCount {
		idx := binary.BigEndian.Uint32(stss[8+i*4 : 12+i*4])
		if idx == 0 {
			return nil, false
		}
		syncIdx[i] = idx - 1 // 0-based sample index
	}
	if !sort.SliceIsSorted(syncIdx, func(i, j int) bool { return syncIdx[i] < syncIdx[j] }) {
		sort.Slice(syncIdx, func(i, j int) bool { return syncIdx[i] < syncIdx[j] })
	}

	type run struct {
		count uint32
		val   int64
	}
	sttsN := int(binary.BigEndian.Uint32(stts[4:8]))
	if sttsN == 0 || len(stts) < 8+sttsN*8 {
		return nil, false
	}
	dtsRuns := make([]run, sttsN)
	for i := range sttsN {
		dtsRuns[i] = run{
			count: binary.BigEndian.Uint32(stts[8+i*8 : 12+i*8]),
			val:   int64(binary.BigEndian.Uint32(stts[12+i*8 : 16+i*8])),
		}
	}

	var cttsRuns []run
	if len(ctts) >= 8 {
		cttsVer := ctts[0]
		cttsN := int(binary.BigEndian.Uint32(ctts[4:8]))
		if len(ctts) >= 8+cttsN*8 {
			cttsRuns = make([]run, cttsN)
			for i := range cttsN {
				raw := binary.BigEndian.Uint32(ctts[12+i*8 : 16+i*8])
				var off int64
				if cttsVer == 1 {
					off = int64(int32(raw))
				} else {
					off = int64(raw)
				}
				cttsRuns[i] = run{
					count: binary.BigEndian.Uint32(ctts[8+i*8 : 12+i*8]),
					val:   off,
				}
			}
		}
	}

	// Cursor helpers to advance through stts and ctts in O(runs + keyframes).
	var dtsPos uint32
	var dtsCur int64
	dtsRunIdx := 0
	dtsAt := func(sample uint32) (int64, bool) {
		for dtsRunIdx < len(dtsRuns) {
			r := dtsRuns[dtsRunIdx]
			if sample < dtsPos+r.count {
				return dtsCur + int64(sample-dtsPos)*r.val, true
			}
			dtsCur += int64(r.count) * r.val
			dtsPos += r.count
			dtsRunIdx++
		}
		return 0, false
	}

	var cttsPos uint32
	cttsRunIdx := 0
	cttsAt := func(sample uint32) int64 {
		for cttsRunIdx < len(cttsRuns) {
			r := cttsRuns[cttsRunIdx]
			if sample < cttsPos+r.count {
				return r.val
			}
			cttsPos += r.count
			cttsRunIdx++
		}
		return 0
	}

	// First sample's PTS is the reference origin (same as firstPTS()).
	firstDTS, ok := dtsAt(0)
	if !ok {
		return nil, false
	}
	firstPTS := firstDTS + cttsAt(0)
	// If an edit list trims past the first sample (not just B-frame reorder
	// alignment), let Media Foundation resolve the edit list instead.
	if elstMediaTime > 0 && elstMediaTime != firstPTS {
		return nil, false
	}

	keys := make([]time.Duration, 0, len(syncIdx))
	ts := int64(timescale)
	for _, sIdx := range syncIdx {
		dts, ok := dtsAt(sIdx)
		if !ok {
			break
		}
		pts := dts + cttsAt(sIdx) - firstPTS
		if pts < 0 {
			pts = 0
		}
		// Compute (pts * 1e9) / timescale avoiding int64 overflow on long videos.
		sec := pts / ts
		rem := pts % ts
		dur := time.Duration(sec)*time.Second + time.Duration(rem*int64(time.Second)/ts)
		if n := len(keys); n == 0 || dur > keys[n-1] {
			keys = append(keys, dur)
		}
	}
	return keys, len(keys) > 0
}
