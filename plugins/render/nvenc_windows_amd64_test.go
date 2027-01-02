//go:build windows && amd64

package render

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestNVEncDirectVideo(t *testing.T) {
	if !hasDirectNVENC("") {
		t.Skip("direct D3D11->NVENC unavailable on this host")
	}

	comp := Composition{
		Width:  320,
		Height: 180,
		FPS:    30,
		Frames: 24,
		View: func(f Frame) {
			// Exercise both changing frames (0..15) and static held frames (16..23)
			// to verify ring pipelining and CopyTarget hold() path.
			ui.Box().Style(style.Dynamic(func() style.Attr {
				step := min(f.Index(), 15)
				return style.Of(style.Width(320), style.Height(180), style.Background(style.RGB(uint8(30+step*10), 120, 220)))
			}))
		},
	}

	for _, tc := range []struct {
		name      string
		codec     Codec
		wantCodec string
	}{
		{"H264", H264, "h264"},
		{"HEVC", HEVC, "hevc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "out-"+tc.wantCodec+".mp4")
			if err := Video(context.Background(), comp, out, Options{
				Renderer: GPU,
				Encoder:  FFmpeg,
				Codec:    tc.codec,
			}); err != nil {
				t.Fatalf("Video(%s): %v", tc.name, err)
			}
			fi, err := os.Stat(out)
			if err != nil || fi.Size() < 1024 {
				t.Fatalf("unexpected output file stat: fi=%v err=%v", fi, err)
			}
			if ffprobe, err := exec.LookPath("ffprobe"); err == nil {
				raw, err := exec.Command(ffprobe,
					"-v", "error", "-select_streams", "v:0",
					"-show_entries", "stream=codec_name,width,height,nb_frames,color_space",
					"-of", "csv=p=0", out,
				).Output()
				if err != nil {
					t.Fatalf("ffprobe failed: %v", err)
				}
				got := strings.TrimSpace(string(raw))
				want := tc.wantCodec + ",320,180,bt709,24"
				if got != want {
					t.Fatalf("ffprobe stream = %q, want %q", got, want)
				}
			}
		})
	}
}

// The default encoder, Media Foundation, never reaches for ffmpeg: NVENC
// encodes only for the FFmpeg encoder.
func TestNVEncOnlyForFFmpegEncoder(t *testing.T) {
	comp := Composition{
		Width: 320, Height: 180, FPS: 30, Frames: 6,
		View: func(Frame) {
			ui.Box().Style(style.Width(320), style.Height(180), style.Background(style.RGB(40, 140, 200)))
		},
	}
	out := filepath.Join(t.TempDir(), "mf.mp4")
	if err := Video(context.Background(), comp, out, Options{Renderer: GPU, FFmpeg: filepath.Join(t.TempDir(), "no-ffmpeg.exe")}); err != nil {
		t.Fatalf("Media Foundation: %v", err)
	}
	if fi, err := os.Stat(out); err != nil || fi.Size() < 512 {
		t.Fatalf("unexpected output: fi=%v err=%v", fi, err)
	}
}
