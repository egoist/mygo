package video

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
)

// What stopped a video the system could not play: VideoPlayer.Err's error
// is one of them by errors.Is, and by errors.As a *PlayError, which tells
// more. Another error, as a file that is not there or a connection that
// broke, is none of the three.
//
// ErrUnsupported, which Open returns, is a system that plays no video at
// all, for lack of a framework; with ErrFormat and ErrNoDecoder it plays
// others.
var (
	// ErrFormat is a video in a container the system does not read, as
	// Matroska on macOS, or whose picture it does not find in it. In
	// browsers, which do not tell the two apart, it is a missing decoder
	// too.
	ErrFormat error = &fault{"the system does not read the video's format", true}
	// ErrNoDecoder is a video whose picture is of a codec the system has
	// no decoder for, as VP9 on macOS or HEVC on a Windows without its
	// extension.
	ErrNoDecoder error = &fault{"the system has no decoder for the video", true}
	// ErrDecode is a video whose picture the system's decoder failed on,
	// or gave none of.
	ErrDecode error = &fault{"the system cannot decode the video", false}
)

// fault is one of the errors above. A video the system lacks something
// for is errors.ErrUnsupported too.
type fault struct {
	text        string
	unsupported bool
}

func (f *fault) Error() string        { return "video: " + f.text }
func (f *fault) Is(target error) bool { return f.unsupported && target == errors.ErrUnsupported }

// PlayError is why the system could not play a video, as VideoPlayer.Err
// returns it:
//
//	var e *video.PlayError
//	if errors.As(p.Err(), &e) && e.Missing != "" {
//		// offer to install e.Missing
//	}
type PlayError struct {
	// Kind is ErrFormat, ErrNoDecoder or ErrDecode, which errors.Is finds.
	Kind error
	// Codec is what the video is in, where the system or its file says:
	// the codec, or for ErrFormat the container. It is the name the
	// system gives it, "vp09" on macOS and Windows and "video/x-av1" on
	// Linux, for a log rather than a person.
	Codec string
	// Missing names what would play the video once installed, for the app
	// to offer in its own words, or "" for nothing known: on Linux the
	// set of GStreamer's plugins, "gst-libav", "gst-plugins-good" or
	// "gst-plugins-bad", which distributions package under names close to
	// it; on Windows the product ID of the codec's extension in the
	// Microsoft Store, which ms-windows-store://pdp/?ProductId= opens.
	Missing string
	// Detail is what the system's framework said, in its words, or "".
	Detail string
}

func (e *PlayError) Error() string {
	s := "video: playback failed"
	if e.Kind != nil {
		s = e.Kind.Error()
	}
	if e.Codec != "" {
		s += " (" + e.Codec + ")"
	}
	if e.Detail != "" {
		s += ": " + e.Detail
	}
	return s
}

func (e *PlayError) Unwrap() error { return e.Kind }

// errNoPictures is a video that played to its end and never showed a
// picture.
func errNoPictures() error {
	return &PlayError{Kind: ErrDecode, Detail: "it played to its end without a picture"}
}

// gstSets are the sets of GStreamer's plugins that read or decode a media
// type, as its missing-plugin messages name them; what it has no entry
// for, gst-libav may decode.
var gstSets = map[string]string{
	"video/quicktime":             "gst-plugins-good",
	"video/x-matroska":            "gst-plugins-good",
	"video/webm":                  "gst-plugins-good",
	"video/x-msvideo":             "gst-plugins-good",
	"video/x-flv":                 "gst-plugins-good",
	"video/mpegts":                "gst-plugins-bad",
	"video/mpeg-sys":              "gst-plugins-bad", // video/mpeg, systemstream=true
	"application/x-hls":           "gst-plugins-bad",
	"application/dash+xml":        "gst-plugins-bad",
	"application/vnd.ms-sstr+xml": "gst-plugins-bad",
	"video/x-vp8":                 "gst-plugins-good",
	"video/x-vp9":                 "gst-plugins-good",
	"image/jpeg":                  "gst-plugins-good",
	"video/x-av1":                 "gst-plugins-bad",
}

// gstContainer is whether a media type GStreamer lacks a plugin for is of
// a container, not of a picture or a sound.
func gstContainer(t string) bool {
	switch t {
	case "video/quicktime", "video/x-matroska", "video/webm", "video/x-msvideo", "video/x-flv", "video/mpegts", "video/mpeg-sys":
		return true
	}
	return strings.HasPrefix(t, "application/")
}

// gstMissing is the error of a video GStreamer lacks the plugin of a
// media type for.
func gstMissing(t, detail string) error {
	e := &PlayError{Kind: ErrNoDecoder, Codec: t, Missing: gstSets[t], Detail: detail}
	if gstContainer(t) {
		e.Kind = ErrFormat
	} else if e.Missing == "" {
		e.Missing = "gst-libav"
	}
	return e
}

// What of GStreamer's errors (GstCoreError, GstStreamError) says why a
// video does not play.
const (
	gstCoreMissingPlugin = 12
	gstStreamNotFound    = 4 // GST_STREAM_ERROR_TYPE_NOT_FOUND
	gstStreamWrongType   = 5
	gstStreamNoCodec     = 6
	gstStreamDecode      = 7
	gstStreamDemux       = 9
)

// gstFault is the error of a video that GStreamer stopped with an error of
// a domain, "gst-core-error-quark" or "gst-stream-error-quark", and a
// code, and its text. missing is the media type it lacked a plugin for as
// the video loaded, or "": what stops a video whose file or server fails
// is that.
func gstFault(domain string, code int32, text, missing string) error {
	if missing != "" && domain != "gst-resource-error-quark" {
		return gstMissing(missing, text)
	}
	switch {
	case domain == "gst-core-error-quark" && code == gstCoreMissingPlugin,
		domain == "gst-stream-error-quark" && code == gstStreamNoCodec:
		return &PlayError{Kind: ErrNoDecoder, Detail: text}
	case domain == "gst-stream-error-quark" && (code == gstStreamNotFound || code == gstStreamWrongType || code == gstStreamDemux):
		return &PlayError{Kind: ErrFormat, Detail: text}
	case domain == "gst-stream-error-quark" && code == gstStreamDecode:
		return &PlayError{Kind: ErrDecode, Detail: text}
	}
	return errors.New("video: " + text)
}

// avFault is the error of a video that AVFoundation failed with an
// NSError of a domain and a code (AVError), and its description.
func avFault(domain string, code int, text string) error {
	if domain == "AVFoundationErrorDomain" {
		switch code {
		case -11828, // AVErrorFileFormatNotRecognized
			-11829: // AVErrorFileFailedToParse
			return &PlayError{Kind: ErrFormat, Detail: text}
		case -11833: // AVErrorDecoderNotFound
			return &PlayError{Kind: ErrNoDecoder, Detail: text}
		case -11821, // AVErrorDecodeFailed
			-11855: // AVErrorUndecodableMediaData
			return &PlayError{Kind: ErrDecode, Detail: text}
		}
	}
	return errors.New("video: " + text)
}

// The extensions of the Microsoft Store that decode what a Windows may
// lack, by the codec as MP4 names it.
var storeCodecs = map[string]string{
	"hvc1": "9NMZLZ57R3T7", // HEVC Video Extensions
	"hev1": "9NMZLZ57R3T7",
	"av01": "9MVZQVXJBQ9V", // AV1 Video Extension
	"vp09": "9N4D0MSMP0PT", // VP9 Video Extensions
	"vp08": "9N4D0MSMP0PT",
	"mp2v": "9N95Q1ZZPMH4", // MPEG-2 Video Extension
}

// mfFault is the error of a video that Media Foundation's media engine
// stopped, by its MF_MEDIA_ENGINE_ERR and HRESULT; codec tells the
// video's, or "", and is asked only for one with no decoder.
func mfFault(code uintptr, hr uint32, detail string, codec func() string) error {
	noDecoder := func(c string) error {
		return &PlayError{Kind: ErrNoDecoder, Codec: c, Missing: storeCodecs[c], Detail: detail}
	}
	switch hr {
	case 0xc00d36c4: // MF_E_UNSUPPORTED_BYTESTREAM_TYPE
		return &PlayError{Kind: ErrFormat, Detail: detail}
	case 0xc00d5212: // MF_E_TOPO_CODEC_NOT_FOUND
		return noDecoder(codec())
	case 0xc004f011:
		// The license of the MPEG-2 decoder, which some editions have
		// not (SL_E_LICENSE_FILE_NOT_INSTALLED).
		return noDecoder("mp2v")
	}
	if code == 3 { // MF_MEDIA_ENGINE_ERR_DECODE
		return &PlayError{Kind: ErrDecode, Detail: detail}
	}
	return errors.New("video: " + detail)
}

// sourceCodec is the codec of the picture of a video in a file or in
// memory, as MP4 names it, "hvc1", or "" where it does not find it.
func sourceCodec(s source) string {
	switch {
	case s.data != nil:
		return codecOf(bytes.NewReader(s.data), int64(len(s.data)))
	case s.path != "":
		f, err := os.Open(s.path)
		if err != nil {
			return ""
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return ""
		}
		return codecOf(f, st.Size())
	}
	return ""
}

// matroskaCodecs are Matroska's names of the codecs the Store has, in the
// Tracks element, which comes before the pictures.
var matroskaCodecs = []struct{ id, codec string }{
	{"V_MPEGH/ISO/HEVC", "hvc1"}, {"V_AV1", "av01"}, {"V_VP9", "vp09"}, {"V_VP8", "vp08"}, {"V_MPEG2", "mp2v"},
}

func codecOf(r io.ReaderAt, size int64) string {
	if size <= 0 {
		return ""
	}
	head := make([]byte, min(size, 64<<10))
	if n, _ := r.ReadAt(head, 0); n < len(head) {
		return ""
	}
	if bytes.HasPrefix(head, []byte("\x1a\x45\xdf\xa3")) {
		for _, c := range matroskaCodecs {
			if bytes.Contains(head, []byte(c.id)) {
				return c.codec
			}
		}
		return ""
	}
	moov, ok := mp4ReadMoovRaw(r, size)
	if !ok {
		return ""
	}
	codec := ""
	mp4WalkBoxes(moov, func(typ string, body []byte) bool {
		if typ != "trak" {
			return true
		}
		mdia := mp4FindBox(body, "mdia")
		if hdlr := mp4FindBox(mdia, "hdlr"); len(hdlr) < 12 || string(hdlr[8:12]) != "vide" {
			return true
		}
		if stsd := mp4FindBox(mp4FindBox(mp4FindBox(mdia, "minf"), "stbl"), "stsd"); len(stsd) >= 16 {
			codec = string(stsd[12:16])
		}
		return false
	})
	return codec
}

// mediaErrorFault is the error of a video that a browser's video element
// failed with a MediaError of a code and a message.
func mediaErrorFault(code int, text string) error {
	switch code {
	case 3: // MEDIA_ERR_DECODE
		return &PlayError{Kind: ErrDecode, Detail: text}
	case 4: // MEDIA_ERR_SRC_NOT_SUPPORTED
		return &PlayError{Kind: ErrFormat, Detail: text}
	}
	return errors.New("video: " + text)
}
