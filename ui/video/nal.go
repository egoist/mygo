package video

import (
	"encoding/binary"
	"slices"
)

// H.264 and HEVC streams are made of NAL units. MP4 and Matroska store
// each after its length, with the parameter sets that say how to decode
// them in a configuration record (avcC, hvcC); MPEG-TS and RTP give them
// after start codes, with the parameter sets among them (Annex B of both
// standards). The systems' decoders are opened with a record, so packets
// in Annex B are rewritten: their parameter sets into a record, the rest
// after lengths.

// The types of NAL units told apart here.
const (
	h264IDR = 5
	h264SPS = 7
	h264PPS = 8
	h264AUD = 9

	hevcFirstIRAP = 16
	hevcLastIRAP  = 23
	hevcVPS       = 32
	hevcSPS       = 33
	hevcPPS       = 34
	hevcAUD       = 35
)

// spsInfo is what a sequence parameter set says of its stream.
type spsInfo struct {
	id     uint32
	w, h   int // cropped, as shown
	chroma uint32
	// depthLuma and depthChroma are the bits of a sample.
	depthLuma, depthChroma uint32
	// reorder is the most pictures that come before one in decoding order
	// and after it in presentation order: how many to hold to give them
	// in presentation order.
	reorder int
}

// nalType is the type of a NAL unit.
func nalType(codec Codec, nal []byte) byte {
	if codec == HEVC {
		return nal[0] >> 1 & 0x3f
	}
	return nal[0] & 0x1f
}

// isKeyNAL reports whether a NAL unit of type t is of a picture that
// decoding may start from.
func isKeyNAL(codec Codec, t byte) bool {
	if codec == HEVC {
		return t >= hevcFirstIRAP && t <= hevcLastIRAP
	}
	return t == h264IDR
}

// eachStartCoded calls fn with each NAL unit of data, in Annex B.
func eachStartCoded(data []byte, fn func(nal []byte)) {
	start := -1
	give := func(end int) {
		if start < 0 {
			return
		}
		// Zeros before a start code pad it; a NAL unit ends in none.
		for end > start && data[end-1] == 0 {
			end--
		}
		if end > start {
			fn(data[start:end])
		}
	}
	for i := 0; i+2 < len(data); {
		switch {
		case data[i+2] > 1:
			i += 3
		case data[i] == 0 && data[i+1] == 0 && data[i+2] == 1:
			give(i)
			start = i + 3
			i += 3
		default:
			i++
		}
	}
	give(len(data))
}

// eachLengthPrefixed calls fn with each NAL unit of data, each after its
// length in size bytes, and reports whether the lengths fit data.
func eachLengthPrefixed(data []byte, size int, fn func(nal []byte)) bool {
	for len(data) > 0 {
		if len(data) < size {
			return false
		}
		n := 0
		for _, b := range data[:size] {
			n = n<<8 | int(b)
		}
		data = data[size:]
		if n < 0 || n > len(data) {
			return false
		}
		if n > 0 {
			fn(data[:n])
		}
		data = data[n:]
	}
	return true
}

// paramSets are the parameter sets a stream in Annex B gave so far, the
// last of each id.
type paramSets struct {
	codec Codec
	sets  []paramSet
}

type paramSet struct {
	typ byte
	id  uint32
	nal []byte
}

// packet rewrites a packet from Annex B to NAL units after lengths of 4
// bytes, taking its parameter sets out. key reports a picture decoding
// may start from, and changed a parameter set that is new or another
// than the last of its id.
func (s *paramSets) packet(data []byte) (out []byte, key, changed bool) {
	out = make([]byte, 0, len(data)+16)
	eachStartCoded(data, func(nal []byte) {
		t := nalType(s.codec, nal)
		if id, ok := s.setID(t, nal); ok {
			changed = s.keep(paramSet{typ: t, id: id, nal: nal}) || changed
			return
		}
		if s.codec == H264 && t == h264AUD || s.codec == HEVC && t == hevcAUD {
			return // where a packet starts, which it already tells
		}
		key = key || isKeyNAL(s.codec, t)
		out = append(binary.BigEndian.AppendUint32(out, uint32(len(nal))), nal...)
	})
	return out, key, changed
}

// setID is the id of a parameter set; ok is false for another NAL unit,
// and for one too damaged to tell.
func (s *paramSets) setID(t byte, nal []byte) (id uint32, ok bool) {
	switch {
	case s.codec == H264 && t == h264SPS:
		sps, ok := parseH264SPS(nal)
		return sps.id, ok
	case s.codec == H264 && t == h264PPS:
		r := newBits(nal[1:])
		id = r.ue()
		return id, !r.over
	case s.codec == HEVC && t == hevcVPS && len(nal) > 2:
		return uint32(nal[2] >> 4), true
	case s.codec == HEVC && t == hevcSPS:
		sps, ok := parseHEVCSPS(nal)
		return sps.id, ok
	case s.codec == HEVC && t == hevcPPS && len(nal) > 2:
		r := newBits(nal[2:])
		id = r.ue()
		return id, !r.over
	}
	return 0, false
}

// keep keeps a parameter set, in the order records list them, and reports
// whether it was not there already.
func (s *paramSets) keep(p paramSet) bool {
	if len(p.nal) > 0xffff {
		return false // more than a record holds
	}
	i, found := slices.BinarySearchFunc(s.sets, p, func(a, b paramSet) int {
		if a.typ != b.typ {
			return int(a.typ) - int(b.typ)
		}
		return int(int64(a.id) - int64(b.id))
	})
	if found && slices.Equal(s.sets[i].nal, p.nal) {
		return false
	}
	p.nal = slices.Clone(p.nal)
	if found {
		s.sets[i] = p
	} else {
		s.sets = slices.Insert(s.sets, i, p)
	}
	return true
}

// of returns the parameter sets of a type.
func (s *paramSets) of(typ byte) [][]byte {
	var nals [][]byte
	for _, p := range s.sets {
		if p.typ == typ {
			nals = append(nals, p.nal)
		}
	}
	return nals
}

// record is the configuration record of the parameter sets, nil until
// there are enough of them to decode with.
func (s *paramSets) record() []byte {
	if s.codec == HEVC {
		return hvcC(s.of(hevcVPS), s.of(hevcSPS), s.of(hevcPPS))
	}
	return avcC(s.of(h264SPS), s.of(h264PPS))
}

// avcC makes an AVCDecoderConfigurationRecord (ISO/IEC 14496-15), for
// lengths of 4 bytes.
func avcC(sps, pps [][]byte) []byte {
	if len(sps) == 0 || len(sps) > 31 || len(pps) == 0 || len(pps) > 255 {
		return nil
	}
	info, ok := parseH264SPS(sps[0])
	if !ok {
		return nil
	}
	b := []byte{1, sps[0][1], sps[0][2], sps[0][3], 0xfc | 3, 0xe0 | byte(len(sps))}
	for _, n := range sps {
		b = append(binary.BigEndian.AppendUint16(b, uint16(len(n))), n...)
	}
	b = append(b, byte(len(pps)))
	for _, n := range pps {
		b = append(binary.BigEndian.AppendUint16(b, uint16(len(n))), n...)
	}
	switch sps[0][1] {
	case 100, 110, 122, 144:
		b = append(b, 0xfc|byte(info.chroma), 0xf8|byte(info.depthLuma-8), 0xf8|byte(info.depthChroma-8), 0)
	}
	return b
}

// hvcC makes an HEVCDecoderConfigurationRecord (ISO/IEC 14496-15), for
// lengths of 4 bytes.
func hvcC(vps, sps, pps [][]byte) []byte {
	if len(vps) == 0 || len(sps) == 0 || len(pps) == 0 {
		return nil
	}
	info, ok := parseHEVCSPS(sps[0])
	if !ok {
		return nil
	}
	head := unescape(sps[0][2:])
	layers, nested := head[0]>>1&7+1, head[0]&1
	b := append([]byte{1}, head[1:13]...) // the profile, tier and level
	b = append(b,
		0xf0, 0, // min_spatial_segmentation_idc: not said
		0xfc, // parallelismType: not said
		0xfc|byte(info.chroma),
		0xf8|byte(info.depthLuma-8),
		0xf8|byte(info.depthChroma-8),
		0, 0, // avgFrameRate: not said
		layers<<3|nested<<2|3,
		3)
	for _, a := range []struct {
		typ  byte
		nals [][]byte
	}{{hevcVPS, vps}, {hevcSPS, sps}, {hevcPPS, pps}} {
		b = append(b, 0x80|a.typ) // all of them are here
		b = binary.BigEndian.AppendUint16(b, uint16(len(a.nals)))
		for _, n := range a.nals {
			b = append(binary.BigEndian.AppendUint16(b, uint16(len(n))), n...)
		}
	}
	return b
}

// parseRecord reads a configuration record: what its first sequence
// parameter set says, and the bytes of a NAL unit's length.
func parseRecord(codec Codec, rec []byte) (info spsInfo, lengthSize int, ok bool) {
	if codec == HEVC {
		if len(rec) < 23 || rec[0] != 1 {
			return spsInfo{}, 0, false
		}
		lengthSize = int(rec[21]&3) + 1
		b := rec[23:]
		for range rec[22] {
			if len(b) < 3 {
				return spsInfo{}, 0, false
			}
			typ, n := b[0]&0x3f, int(binary.BigEndian.Uint16(b[1:]))
			b = b[3:]
			for range n {
				if len(b) < 2 || len(b)-2 < int(binary.BigEndian.Uint16(b)) {
					return spsInfo{}, 0, false
				}
				nal := b[2 : 2+int(binary.BigEndian.Uint16(b))]
				b = b[2+len(nal):]
				if typ == hevcSPS {
					info, ok = parseHEVCSPS(nal)
					return info, lengthSize, ok
				}
			}
		}
		return spsInfo{}, 0, false
	}
	if len(rec) < 8 || rec[0] != 1 || rec[5]&0x1f == 0 {
		return spsInfo{}, 0, false
	}
	n := int(binary.BigEndian.Uint16(rec[6:]))
	if len(rec)-8 < n {
		return spsInfo{}, 0, false
	}
	info, ok = parseH264SPS(rec[8 : 8+n])
	return info, int(rec[4]&3) + 1, ok
}

// parseH264SPS reads a sequence parameter set of H.264 (7.3.2.1.1).
func parseH264SPS(nal []byte) (spsInfo, bool) {
	if len(nal) < 5 {
		return spsInfo{}, false
	}
	profile, constraints, level := nal[1], nal[2], nal[3]
	r := newBits(nal[4:])
	s := spsInfo{id: r.ue(), chroma: 1, depthLuma: 8, depthChroma: 8}
	separate := false
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		if s.chroma = r.ue(); s.chroma == 3 {
			separate = r.bit() == 1
		}
		s.depthLuma, s.depthChroma = 8+r.ue(), 8+r.ue()
		r.bit() // qpprime_y_zero_transform_bypass_flag
		if r.bit() == 1 {
			lists := 8
			if s.chroma == 3 {
				lists = 12
			}
			for i := range lists {
				if r.bit() == 0 {
					continue
				}
				size := 16
				if i >= 6 {
					size = 64
				}
				last, next := int32(8), int32(8)
				for range size {
					if next != 0 {
						next = (last + r.se()) & 0xff
					}
					if next != 0 {
						last = next
					}
				}
			}
		}
	}
	r.ue() // log2_max_frame_num_minus4
	order := r.ue()
	switch order {
	case 0:
		r.ue() // log2_max_pic_order_cnt_lsb_minus4
	case 1:
		r.bit()
		r.se()
		r.se()
		for n := r.ue(); n > 0 && !r.over; n-- {
			r.se()
		}
	}
	r.ue() // max_num_ref_frames
	r.bit()
	mbW, mapH := r.ue()+1, r.ue()+1
	fields := 1 - r.bit() // !frame_mbs_only_flag
	if fields == 1 {
		r.bit()
	}
	r.bit() // direct_8x8_inference_flag
	mbH := mapH * (1 + fields)
	if r.over || mbW > 1<<12 || mbH > 1<<12 || s.id > 31 || s.chroma > 3 || s.depthLuma > 14 || s.depthChroma > 14 {
		return spsInfo{}, false
	}
	s.w, s.h = int(mbW)*16, int(mbH)*16
	if r.bit() == 1 {
		x, y := uint32(1), uint32(1)
		if !separate && (s.chroma == 1 || s.chroma == 2) {
			x = 2
		}
		if !separate && s.chroma == 1 {
			y = 2
		}
		s.crop(r, x, y*(1+fields))
	}
	// How far the pictures are out of order: what the stream says, none
	// where it has no B pictures or says that the orders are the same,
	// or else as many as its level lets it hold.
	s.reorder = h264MaxHeld(level, constraints&0x10 != 0 && profile != 100, int(mbW*mbH))
	if order == 2 || profile == 66 {
		s.reorder = 0
	}
	if r.bit() == 1 {
		if n, ok := h264VUIReorder(r); ok {
			s.reorder = min(n, 16)
		}
	}
	return s, s.w > 0 && s.h > 0
}

// h264VUIReorder reads a VUI (E.1.1) for its max_num_reorder_frames; ok
// is false for one that does not say.
func h264VUIReorder(r *bits) (int, bool) {
	if r.bit() == 1 && r.u(8) == 255 { // Extended_SAR
		r.u(32)
	}
	if r.bit() == 1 {
		r.bit()
	}
	if r.bit() == 1 {
		r.u(4)
		if r.bit() == 1 {
			r.u(24)
		}
	}
	if r.bit() == 1 {
		r.ue()
		r.ue()
	}
	if r.bit() == 1 {
		r.u(32)
		r.u(32)
		r.bit()
	}
	hrd := uint32(0)
	for range 2 {
		if r.bit() == 0 {
			continue
		}
		hrd = 1
		n := r.ue() + 1
		r.u(8)
		for ; n > 0 && !r.over; n-- {
			r.ue()
			r.ue()
			r.bit()
		}
		r.u(20)
	}
	if hrd == 1 {
		r.bit()
	}
	r.bit()
	if r.bit() == 0 {
		return 0, false
	}
	r.bit()
	for range 4 {
		r.ue()
	}
	n := r.ue()
	return int(n), !r.over && n <= 16
}

// h264MaxHeld is the most pictures of mbs macroblocks that a decoder of
// the level holds (MaxDpbFrames, A.3.1 and table A-1).
func h264MaxHeld(level byte, level1b bool, mbs int) int {
	var most int
	switch {
	case level < 11 || level == 11 && level1b:
		most = 396
	case level == 11:
		most = 900
	case level < 21:
		most = 2376
	case level == 21:
		most = 4752
	case level < 31:
		most = 8100
	case level == 31:
		most = 18000
	case level == 32:
		most = 20480
	case level < 42:
		most = 32768
	case level == 42:
		most = 34816
	case level == 50:
		most = 110400
	case level < 60:
		most = 184320
	default:
		most = 696320
	}
	return min(most/max(mbs, 1), 16)
}

// parseHEVCSPS reads a sequence parameter set of HEVC (7.3.2.2.1).
func parseHEVCSPS(nal []byte) (spsInfo, bool) {
	if len(nal) < 16 {
		return spsInfo{}, false
	}
	r := newBits(nal[2:])
	r.u(4) // sps_video_parameter_set_id
	layers := r.u(3)
	r.bit()
	r.u(32) // general_profile_*, 88 bits, and general_level_idc
	r.u(32)
	r.u(32)
	var profile, level [8]bool
	for i := range layers {
		profile[i], level[i] = r.bit() == 1, r.bit() == 1
	}
	if layers > 0 {
		r.u(2 * (8 - layers))
	}
	for i := range layers {
		if profile[i] {
			r.u(32)
			r.u(32)
			r.u(24)
		}
		if level[i] {
			r.u(8)
		}
	}
	s := spsInfo{id: r.ue(), chroma: r.ue()}
	separate := s.chroma == 3 && r.bit() == 1
	w, h := r.ue(), r.ue()
	if r.over || w > 1<<16 || h > 1<<16 || s.id > 15 || s.chroma > 3 {
		return spsInfo{}, false
	}
	s.w, s.h = int(w), int(h)
	if r.bit() == 1 {
		x, y := uint32(1), uint32(1)
		if !separate && (s.chroma == 1 || s.chroma == 2) {
			x = 2
		}
		if !separate && s.chroma == 1 {
			y = 2
		}
		s.crop(r, x, y)
	}
	s.depthLuma, s.depthChroma = 8+r.ue(), 8+r.ue()
	r.ue() // log2_max_pic_order_cnt_lsb_minus4
	first := layers
	if r.bit() == 1 { // sps_sub_layer_ordering_info_present_flag
		first = 0
	}
	for ; first <= layers; first++ {
		r.ue() // sps_max_dec_pic_buffering_minus1
		s.reorder = int(min(r.ue(), 16))
		r.ue() // sps_max_latency_increase_plus1
	}
	return s, !r.over && s.w > 0 && s.h > 0 && s.depthLuma <= 16 && s.depthChroma <= 16
}

// crop takes off the size what a parameter set crops, in units of x×y.
func (s *spsInfo) crop(r *bits, x, y uint32) {
	left, right, top, bottom := r.ue(), r.ue(), r.ue(), r.ue()
	s.w -= int((uint64(left) + uint64(right)) * uint64(x))
	s.h -= int((uint64(top) + uint64(bottom)) * uint64(y))
}

// unescape takes out the bytes that keep start codes out of a NAL unit.
func unescape(nal []byte) []byte {
	out := make([]byte, 0, len(nal))
	zeros := 0
	for _, b := range nal {
		if zeros >= 2 && b == 3 {
			zeros = 0
			continue
		}
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
		out = append(out, b)
	}
	return out
}

// bits reads the bits of a parameter set. Past its end it reads zeros,
// and over is set.
type bits struct {
	b    []byte
	pos  int
	over bool
}

func newBits(nal []byte) *bits { return &bits{b: unescape(nal)} }

func (r *bits) bit() uint32 {
	if r.pos >= 8*len(r.b) {
		r.over = true
		return 0
	}
	v := r.b[r.pos/8] >> (7 - r.pos%8) & 1
	r.pos++
	return uint32(v)
}

func (r *bits) u(n uint32) uint32 {
	var v uint32
	for range n {
		v = v<<1 | r.bit()
	}
	return v
}

// ue reads an unsigned Exp-Golomb code (9.1).
func (r *bits) ue() uint32 {
	n := uint32(0)
	for r.bit() == 0 {
		if n++; n > 31 || r.over {
			r.over = true
			return 0
		}
	}
	return 1<<n - 1 + r.u(n)
}

// se reads a signed Exp-Golomb code (9.1.1).
func (r *bits) se() int32 {
	v := r.ue()
	if v&1 == 1 {
		return int32(v/2 + 1)
	}
	return -int32(v / 2)
}

// vpcC makes a VPCodecConfigurationRecord (VP Codec ISO Media File Format
// Binding) of the uncompressed header of a VP9 packet, and returns the size
// it says; nil for one that is no keyframe.
func vpcC(data []byte) (rec []byte, w, h int) {
	r := &bits{b: data}
	if r.u(2) != 2 {
		return nil, 0, 0
	}
	profile := r.bit() | r.bit()<<1
	if profile == 3 {
		r.bit()
	}
	if r.bit() == 1 || r.bit() == 1 { // show_existing_frame, or no keyframe
		return nil, 0, 0
	}
	r.u(2)
	if r.u(24) != 0x498342 {
		return nil, 0, 0
	}
	depth := uint32(8)
	if profile >= 2 {
		depth = 10 + 2*r.bit()
	}
	chroma, full := uint32(1), uint32(0) // 4:2:0
	space := r.u(3)
	if space != 7 {
		full = r.bit()
		if profile&1 == 1 {
			switch x, y := r.bit(), r.bit(); {
			case x == 1 && y == 0:
				chroma = 2
			case x == 0:
				chroma = 3
			}
			r.bit()
		}
	} else {
		chroma, full = 3, 1
		if profile&1 == 1 {
			r.bit()
		}
	}
	w, h = int(r.u(16))+1, int(r.u(16))+1
	if r.over {
		return nil, 0, 0
	}
	// The spaces' MatrixCoefficients (ISO/IEC 23091-2): not said, BT.601,
	// BT.709, SMPTE 170M, SMPTE 240M, BT.2020, reserved, RGB.
	matrix := [8]byte{2, 6, 1, 6, 7, 9, 2, 0}[space]
	const level, unspecified = 10, 2
	return []byte{1, 0, 0, 0, byte(profile), level, byte(depth<<4 | chroma<<1 | full), unspecified, unspecified, matrix, 0, 0}, w, h
}
