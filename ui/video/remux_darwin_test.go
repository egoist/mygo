package video

import (
	"embed"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/ui"
)

// testdata/remux holds files as mkvmerge writes them, and as a recorder
// does, which make.sh makes.
//
//go:embed testdata/remux/*.mkv
var remuxFiles embed.FS

// TestMatroskaPlays checks that Matroska files unlike those of the format
// matrix show the pictures they should, after seeks too, and end, and that
// AVFoundation decodes their sound: with B-frames across open GOPs, sound
// laced, blocks in groups, and no sizes nor index.
func TestMatroskaPlays(t *testing.T) {
	for _, name := range []string{"h264_aac_laced.mkv", "hevc_ac3_laced.mkv", "h264_mp3_groups.mkv", "h264_opus_live.mkv"} {
		t.Run(name, func(t *testing.T) {
			data, err := remuxFiles.ReadFile("testdata/remux/" + name)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			for how, open := range map[string]func() (*ui.VideoPlayer, error){
				"Open":     func() (*ui.VideoPlayer, error) { return Open(path) },
				"OpenData": func() (*ui.VideoPlayer, error) { return OpenData(data) },
				"OpenURL":  func() (*ui.VideoPlayer, error) { return OpenURL(fileURL(path)) },
			} {
				t.Run(how, func(t *testing.T) {
					if err := matrixPlay(t, open, plays); err != nil {
						t.Error(err)
					}
				})
			}

			eng, err := newEngine(source{data: data})
			if err != nil {
				t.Fatal(err)
			}
			e := eng.(*avEngine)
			defer e.Close()
			e.SetMuted(true)
			wait.Until(t, "the first picture", func() bool {
				_, _, ok := e.Frame(time.Now())
				return ok
			})
			defer pooled()()
			sound := send(send(e.item, "asset"), "tracksWithMediaType:", nsString("soun"))
			if n := msgInt(sound, sel("count")); n != 1 || !msgBool(send(sound, "firstObject"), sel("isDecodable")) {
				t.Errorf("AVFoundation finds %d tracks of sound that it decodes, want 1", n)
			}
		})
	}
}

// TestRemuxedCloses checks that a file is closed once its player is,
// whether its index was read or not, and that one the package cannot
// remux says so.
func TestRemuxedCloses(t *testing.T) {
	data, err := remuxFiles.ReadFile("testdata/remux/h264_aac_laced.mkv")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "video.mkv")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	opened := func() *avEngine {
		eng, err := newEngine(source{url: fileURL(path), path: path})
		if err != nil {
			t.Fatal(err)
		}
		return eng.(*avEngine)
	}
	closes := func(e *avEngine) {
		t.Helper()
		e.Close()
		wait.Until(t, "the file closed", func() bool {
			e.remuxed.mu.Lock()
			defer e.remuxed.mu.Unlock()
			return e.remuxed.uses == 0 && e.remuxed.close == nil
		})
	}
	closes(opened())
	e := opened()
	e.SetMuted(true)
	wait.Until(t, "the first picture", func() bool {
		_, _, ok := e.Frame(time.Now())
		return ok
	})
	closes(e)
	if e.remuxed.answer(objc.ID(0)) {
		t.Error("a closed file answers a request")
	}

	if err := os.WriteFile(path, data[:200], 0o644); err != nil { // its header, and no pictures
		t.Fatal(err)
	}
	e = opened()
	wait.Until(t, "the error", func() bool {
		st, _ := e.State()
		return st == ui.VideoFailed
	})
	if _, err := e.State(); err != e.remuxed.fault() && err.Error() != e.remuxed.fault().Error() {
		t.Errorf("failed with %v, want %v", err, e.remuxed.fault())
	}
	closes(e)
}
