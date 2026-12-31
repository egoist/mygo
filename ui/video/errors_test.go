package video

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestFaults checks what each framework's errors say of a video, by the
// domains and codes the frameworks give.
func TestFaults(t *testing.T) {
	none := func() string { return "" }
	is := func(c string) func() string { return func() string { return c } }
	const stream, core, resource = "gst-stream-error-quark", "gst-core-error-quark", "gst-resource-error-quark"
	for _, c := range []struct {
		name    string
		err     error
		kind    error // nil for one of none
		codec   string
		missing string
	}{
		{"avf: cannot open", avFault("AVFoundationErrorDomain", -11828, "Cannot Open"), ErrFormat, "", ""},
		{"avf: cannot decode", avFault("AVFoundationErrorDomain", -11833, "Cannot Decode"), ErrNoDecoder, "", ""},
		{"avf: decode failed", avFault("AVFoundationErrorDomain", -11821, "Cannot Decode"), ErrDecode, "", ""},
		{"avf: no such file", avFault("NSURLErrorDomain", -1100, "not found"), nil, "", ""},
		{"mf: container", mfFault(4, 0xc00d36c4, "", none), ErrFormat, "", ""},
		{"mf: HEVC", mfFault(4, 0xc00d5212, "", is("hvc1")), ErrNoDecoder, "hvc1", "9NMZLZ57R3T7"},
		{"mf: AV1", mfFault(4, 0xc00d5212, "", is("av01")), ErrNoDecoder, "av01", "9MVZQVXJBQ9V"},
		{"mf: a codec not found out", mfFault(4, 0xc00d5212, "", none), ErrNoDecoder, "", ""},
		{"mf: MPEG-2's license", mfFault(4, 0xc004f011, "", none), ErrNoDecoder, "mp2v", "9N95Q1ZZPMH4"},
		{"mf: decode", mfFault(3, 0x80004005, "", none), ErrDecode, "", ""},
		{"mf: network", mfFault(2, 0x80072ee7, "", none), nil, "", ""},
		{"gst: MPEG-TS", gstFault(stream, 1, "Internal data stream error.", "video/mpegts"), ErrFormat, "video/mpegts", "gst-plugins-bad"},
		{"gst: MPEG-PS", gstFault(stream, 1, "Internal data stream error.", "video/mpeg-sys"), ErrFormat, "video/mpeg-sys", "gst-plugins-bad"},
		{"gst: HLS", gstFault(core, 12, "missing a plug-in", "application/x-hls"), ErrFormat, "application/x-hls", "gst-plugins-bad"},
		{"gst: H.264", gstFault(core, 12, "missing a plug-in", "video/x-h264"), ErrNoDecoder, "video/x-h264", "gst-libav"},
		{"gst: AV1, its sound playing", gstMissing("video/x-av1", ""), ErrNoDecoder, "video/x-av1", "gst-plugins-bad"},
		{"gst: not a video", gstFault(stream, 5, "not known-media", ""), ErrFormat, "", ""},
		{"gst: decode", gstFault(stream, 7, "no valid frames", ""), ErrDecode, "", ""},
		{"gst: a server's error, with a cover no plugin decodes", gstFault(resource, 5, "Not Found", "image/jpeg"), nil, "", ""},
		{"browser: decode", mediaErrorFault(3, ""), ErrDecode, "", ""},
		{"browser: not supported", mediaErrorFault(4, ""), ErrFormat, "", ""},
		{"browser: network", mediaErrorFault(2, "gone"), nil, "", ""},
		{"no pictures", errNoPictures(), ErrDecode, "", ""},
	} {
		e, ok := errors.AsType[*PlayError](c.err)
		if ok != (c.kind != nil) {
			t.Errorf("%s: %v: a PlayError %v", c.name, c.err, ok)
			continue
		}
		if !ok {
			continue
		}
		if !errors.Is(c.err, c.kind) || e.Codec != c.codec || e.Missing != c.missing {
			t.Errorf("%s: %v, codec %q, missing %q; want %v, %q, %q", c.name, e.Kind, e.Codec, e.Missing, c.kind, c.codec, c.missing)
		}
		if errors.Is(c.err, ErrUnsupported) {
			t.Errorf("%s: it is a system of no framework", c.name)
		}
		if want := c.kind != ErrDecode; errors.Is(c.err, errors.ErrUnsupported) != want {
			t.Errorf("%s: errors.ErrUnsupported %v, want %v", c.name, !want, want)
		}
	}
	if got := (&PlayError{Detail: "failed"}).Error(); got == "" {
		t.Error("PlayError with nil Kind returned empty string")
	}
}

// TestSourceCodec checks the codecs found in files and in memory, which
// Media Foundation's errors do not name.
func TestSourceCodec(t *testing.T) {
	for file, want := range map[string]string{
		"mp4_h264_aac.mp4": "avc1", "mp4_hevc_aac.mp4": "hvc1", "fmp4_av1_aac.mp4": "av01", "mp4_vp9_opus.mp4": "vp09",
		"mkv_hevc_aac.mkv": "hvc1", "webm_vp9_opus.webm": "vp09", "webm_av1_opus.webm": "av01",
		"mkv_h264_aac.mkv": "", "ts_hevc_aac.ts": "", // not looked for
	} {
		data, err := matrixFiles.ReadFile("testdata/matrix/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if got := sourceCodec(source{data: data}); got != want {
			t.Errorf("%s in memory: %q, want %q", file, got, want)
		}
		path := filepath.Join(t.TempDir(), file)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if got := sourceCodec(source{path: path}); got != want {
			t.Errorf("%s in a file: %q, want %q", file, got, want)
		}
	}
	if got := sourceCodec(source{url: "https://example.com/a.mp4"}); got != "" {
		t.Errorf("over HTTP: %q", got)
	}
}

// TestNotAVideo checks that a file that is no video fails with ErrFormat,
// and one that is not there with another error.
func TestNotAVideo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.mp4")
	if err := os.WriteFile(path, []byte("These are notes, and no video at all, of some length."), 0o644); err != nil {
		t.Fatal(err)
	}
	fails := func(path string) error {
		p, err := Open(path)
		if errors.Is(err, ErrUnsupported) {
			t.Skip(err)
		}
		if err != nil {
			return err
		}
		defer p.Close()
		tt := ui.NewTester(func() { ui.Video(p).Style(style.Width(64), style.Height(48)) }, 64, 48)
		wait.Until(t, "an error", func() bool { tt.Frame(); return p.Err() != nil })
		return p.Err()
	}
	if err := fails(path); !errors.Is(err, ErrFormat) {
		t.Errorf("a text: %v, want ErrFormat", err)
	}
	if err := fails(path + ".gone"); errors.Is(err, ErrFormat) || errors.Is(err, ErrNoDecoder) || errors.Is(err, ErrDecode) {
		t.Errorf("no file: %v", err)
	}
}
