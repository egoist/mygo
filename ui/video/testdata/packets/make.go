//go:build ignore

// Makes the samples of the decoder's tests with ffmpeg and ffprobe: the
// packets of streams, as Matroska stores them, in decoding order.
//
//	go run make.go
//
// Picture n has luma 4n+16 (frames, 48 of them at 24 a second), so that a
// test tells which it got; hardware decoders take none much smaller. A file is the length of the stream's
// configuration record, the record, the pictures' width and height, then
// for each packet its time in milliseconds, 1 for a keyframe, its length
// and its bytes; the numbers in 32 bits, little-endian.
package main

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	for _, s := range []struct{ name, size, pix, args string }{
		{"h264", "128x96", "yuv420p", "-c:v libx264 -g 24 -bf 3 -x264-params b-pyramid=normal:b-adapt=0:open-gop=1"},
		{"h264_192x128", "192x128", "yuv420p", "-c:v libx264 -g 24 -bf 2 -x264-params b-adapt=0"},
		{"h264_hi10", "128x96", "yuv420p10le", "-c:v libx264 -g 24 -bf 2"},
		{"hevc", "128x96", "yuv420p", "-c:v libx265 -x265-params keyint=24:bframes=3:b-adapt=0:log-level=error"},
		{"hevc_main10", "128x96", "yuv420p10le", "-c:v libx265 -x265-params keyint=24:log-level=error"},
		{"av1", "128x96", "yuv420p", "-c:v libsvtav1 -preset 8 -g 24"},
		{"vp9", "128x96", "yuv420p", "-c:v libvpx-vp9 -g 24"},
	} {
		mkv := filepath.Join(os.TempDir(), "mygo-"+s.name+".mkv")
		src := "color=black:s=" + s.size + ":r=24:d=2,format=yuv420p,geq=lum='N*4+16':cb=128:cr=128,format=" + s.pix
		run("ffmpeg", append(append([]string{"-v", "error", "-y", "-f", "lavfi", "-i", src}, strings.Fields(s.args)...), mkv)...)
		var probe struct {
			Streams []struct {
				Width, Height int
				Extradata     string
			}
			Packets []struct {
				PTS   string `json:"pts_time"`
				Flags string
				Data  string
			}
		}
		out := run("ffprobe", "-v", "error", "-show_data", "-of", "json",
			"-show_entries", "stream=width,height,extradata:packet=pts_time,flags,data", mkv)
		if err := json.Unmarshal(out, &probe); err != nil {
			log.Fatal(err)
		}
		os.Remove(mkv)
		st := probe.Streams[0]
		var b []byte
		put := func(n int) { b = binary.LittleEndian.AppendUint32(b, uint32(n)) }
		record := dump(st.Extradata)
		put(len(record))
		b = append(b, record...)
		put(st.Width)
		put(st.Height)
		for _, p := range probe.Packets {
			t, err := strconv.ParseFloat(p.PTS, 64)
			if err != nil {
				log.Fatal(err)
			}
			data := dump(p.Data)
			put(int(t*1000 + 0.5))
			put(strings.Count(p.Flags, "K"))
			put(len(data))
			b = append(b, data...)
		}
		if err := os.WriteFile(s.name+".packets", b, 0o644); err != nil {
			log.Fatal(err)
		}
		log.Println(s.name, len(probe.Packets), "packets,", len(b), "bytes")
	}
}

func run(name string, args ...string) []byte {
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		log.Fatal(name, ": ", err)
	}
	return out
}

// dump reads ffprobe's hexadecimal dump: lines of an offset, the bytes in
// groups of two and, after two spaces, their text.
func dump(s string) []byte {
	var b []byte
	for line := range strings.Lines(s) {
		_, rest, ok := strings.Cut(line, ": ")
		if !ok {
			continue
		}
		digits, _, _ := strings.Cut(rest, "  ")
		h, err := hex.DecodeString(strings.ReplaceAll(digits, " ", ""))
		if err != nil {
			log.Fatal(err)
		}
		b = append(b, h...)
	}
	return b
}
