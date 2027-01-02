package video

import (
	"bytes"
	"testing"
)

// TestParamSets makes the configuration records of streams in Annex B, and
// compares them with those the encoder's muxer wrote.
func TestParamSets(t *testing.T) {
	for _, tt := range []struct {
		name          string
		w, h, reorder int
		depth         uint32
	}{
		{"h264", 128, 96, 2, 8},
		{"h264_192x128", 192, 128, 2, 8},
		{"h264_hi10", 128, 96, 2, 10},
		{"hevc", 128, 96, 2, 8},
		{"hevc_main10", 128, 96, 2, 10},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lp, pkts := loadPackets(t, tt.name)
			_, annexB := toAnnexB(t, lp, pkts)
			s := &paramSets{codec: lp.Codec}
			for i, p := range annexB {
				data, key, changed := s.packet(p.Data)
				if key != pkts[i].Key && tt.name != "h264" { // whose GOPs are open
					t.Errorf("packet %d: key %v, want %v", i, key, pkts[i].Key)
				}
				if changed != (i == 0) {
					t.Errorf("packet %d: parameter sets changed: %v", i, changed)
				}
				if !bytes.Equal(data, pkts[i].Data) {
					t.Errorf("packet %d is not as Matroska has it", i)
				}
			}
			info, n, ok := parseRecord(lp.Codec, s.record())
			if !ok || n != 4 || info.w != tt.w || info.h != tt.h || info.depthLuma != tt.depth || info.depthChroma != tt.depth || info.chroma != 1 || info.reorder != tt.reorder {
				t.Errorf("the record says %+v, lengths of %d, %v", info, n, ok)
			}
			if lp.Codec == H264 && !bytes.Equal(s.record(), lp.Config) {
				t.Errorf("record\n%x, want\n%x", s.record(), lp.Config)
			}
			// The muxer's says more of HEVC: how it may decode in parallel.
			if got, want := s.record(), lp.Config; lp.Codec == HEVC && (!bytes.Equal(got[:13], want[:13]) || !bytes.Equal(got[16:19], want[16:19]) || got[21] != want[21]) {
				t.Errorf("record begins\n%x, want\n%x", got[:23], want[:23])
			}
		})
	}
}

// TestStartCodes splits NAL units after start codes of 3 and 4 bytes, with
// zeros after them.
func TestStartCodes(t *testing.T) {
	var got [][]byte
	eachStartCoded([]byte{9, 0, 0, 0, 1, 0x65, 0, 0, 3, 1, 0, 0, 1, 0x41, 7, 0, 0, 0, 0, 1, 0, 0, 1, 0x41}, func(nal []byte) { got = append(got, nal) })
	want := [][]byte{{0x65, 0, 0, 3, 1}, {0x41, 7}, {0x41}}
	if len(got) != len(want) {
		t.Fatalf("%x, want %x", got, want)
	}
	for i := range want {
		if !bytes.Equal(got[i], want[i]) {
			t.Errorf("%x, want %x", got, want)
		}
	}
}

// FuzzParamSets has streams of any bytes make no parser panic.
func FuzzParamSets(f *testing.F) {
	for _, name := range []string{"h264", "h264_hi10", "hevc", "vp9"} {
		c, pkts := loadPackets(f, name)
		f.Add(pkts[0].Data)
		if c.Codec != VP9 {
			_, annexB := toAnnexB(f, c, pkts)
			f.Add(annexB[0].Data)
			f.Add(c.Config)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, codec := range []Codec{H264, HEVC} {
			s := &paramSets{codec: codec}
			s.packet(data)
			if rec := s.record(); rec != nil {
				if _, _, ok := parseRecord(codec, rec); !ok {
					t.Errorf("the record %x does not parse", rec)
				}
			}
			parseRecord(codec, data)
			eachLengthPrefixed(data, 4, func([]byte) {})
		}
		vpcC(data)
	})
}
