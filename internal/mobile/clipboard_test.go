package mobile

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/mobile/wire"
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/transfer"
)

// TestClipboardFormatsDoNotRead: listing the formats asks what there is,
// and leaves the contents, which the system asks the user about, unread.
func TestClipboardFormatsDoNotRead(t *testing.T) {
	b, h := startBackend(t)
	h.mu.Lock()
	h.answer = func(op uint64, _ *wire.Reader) []byte {
		if op != wire.CallClipboardHolds {
			return nil
		}
		var w wire.Writer
		w.Bool(true)
		w.Bool(true)
		return w.Buf
	}
	h.mu.Unlock()
	c := b.Clipboard()
	if got := c.Formats(); !slices.Equal(got, []transfer.Format{transfer.Text, transfer.PNG}) {
		t.Errorf("formats: %v", got)
	}
	if got := c.AvailableFormats(); !slices.Equal(got, []string{"text/plain", "image/png"}) {
		t.Errorf("available formats: %v", got)
	}
	if h.called(wire.CallClipboardText) || h.called(wire.CallClipboardImage) {
		t.Error("the clipboard was read")
	}
}

func TestClipboardReadData(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

	setup := func(t *testing.T, holdsText, holdsImage bool, text string, textOK bool, png []byte) (platform.Clipboard, *fakeHost) {
		t.Helper()
		b, h := startBackend(t)
		h.mu.Lock()
		h.answer = func(op uint64, _ *wire.Reader) []byte {
			var w wire.Writer
			switch op {
			case wire.CallClipboardHolds:
				w.Bool(holdsText)
				w.Bool(holdsImage)
				return w.Buf
			case wire.CallClipboardText:
				w.String(text)
				w.Bool(textOK)
				return w.Buf
			case wire.CallClipboardImage:
				w.Bytes(png)
				return w.Buf
			}
			return nil
		}
		h.mu.Unlock()
		return b.Clipboard(), h
	}

	callCount := func(h *fakeHost, op uint64) int {
		h.mu.Lock()
		defer h.mu.Unlock()
		n := 0
		for _, c := range h.calls {
			if c == op {
				n++
			}
		}
		return n
	}

	t.Run("nil formats reads all advertised representations", func(t *testing.T) {
		c, h := setup(t, true, true, "hello", true, pngBytes)
		d, err := c.ReadData(nil)
		if err != nil {
			t.Fatalf("ReadData(nil) error = %v", err)
		}
		gotText, err := d.Read(transfer.Text)
		if err != nil || string(gotText) != "hello" {
			t.Errorf("text = %q (err=%v), want %q", gotText, err, "hello")
		}
		gotPNG, err := d.Read(transfer.PNG)
		if err != nil || !bytes.Equal(gotPNG, pngBytes) {
			t.Errorf("png = %x (err=%v), want %x", gotPNG, err, pngBytes)
		}
		if callCount(h, wire.CallClipboardText) != 1 || callCount(h, wire.CallClipboardImage) != 1 {
			t.Errorf("calls text=%d image=%d, want 1 each", callCount(h, wire.CallClipboardText), callCount(h, wire.CallClipboardImage))
		}
	})

	t.Run("nil formats on empty clipboard returns empty data without reading", func(t *testing.T) {
		c, h := setup(t, false, false, "", false, nil)
		d, err := c.ReadData(nil)
		if err != nil {
			t.Fatalf("ReadData(nil) error = %v", err)
		}
		if len(d.Formats()) != 0 {
			t.Errorf("Formats() = %v, want empty", d.Formats())
		}
		if h.called(wire.CallClipboardText) || h.called(wire.CallClipboardImage) {
			t.Error("empty clipboard triggered native read")
		}
	})

	t.Run("explicit unsupported format returns ErrFormat without reading", func(t *testing.T) {
		c, h := setup(t, true, false, "hello", true, nil)
		_, err := c.ReadData([]transfer.Format{transfer.HTML})
		if !errors.Is(err, transfer.ErrFormat) {
			t.Fatalf("ReadData(HTML) err = %v, want ErrFormat", err)
		}
		if h.called(wire.CallClipboardHolds) || h.called(wire.CallClipboardText) || h.called(wire.CallClipboardImage) {
			t.Error("unsupported-only ReadData made unnecessary native calls")
		}
	})

	t.Run("explicit unavailable PNG returns ErrFormat without reading image", func(t *testing.T) {
		c, h := setup(t, true, false, "hello", true, nil)
		_, err := c.ReadData([]transfer.Format{transfer.PNG})
		if !errors.Is(err, transfer.ErrFormat) {
			t.Fatalf("ReadData(PNG) err = %v, want ErrFormat", err)
		}
		if h.called(wire.CallClipboardImage) || h.called(wire.CallClipboardText) {
			t.Error("unavailable format triggered native clipboard read")
		}
	})

	t.Run("duplicate requested formats read native clipboard once", func(t *testing.T) {
		c, h := setup(t, true, false, "once", true, nil)
		d, err := c.ReadData([]transfer.Format{transfer.Text, transfer.Text})
		if err != nil {
			t.Fatalf("ReadData err = %v", err)
		}
		got, err := d.Read(transfer.Text)
		if err != nil || string(got) != "once" {
			t.Errorf("text = %q (err=%v), want %q", got, err, "once")
		}
		if got := callCount(h, wire.CallClipboardText); got != 1 {
			t.Errorf("CallClipboardText called %d times, want 1", got)
		}
	})

	t.Run("mixed unsupported and available formats returns matching representation", func(t *testing.T) {
		c, h := setup(t, true, false, "plain", true, nil)
		d, err := c.ReadData([]transfer.Format{transfer.HTML, transfer.PNG, transfer.Text})
		if err != nil {
			t.Fatalf("ReadData err = %v", err)
		}
		got, err := d.Read(transfer.Text)
		if err != nil || string(got) != "plain" {
			t.Errorf("text = %q (err=%v), want %q", got, err, "plain")
		}
		if h.called(wire.CallClipboardImage) {
			t.Error("unavailable PNG triggered CallClipboardImage")
		}
	})
}

func TestClipboardWriteData(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

	setup := func(t *testing.T) (platform.Clipboard, *fakeHost, *[]string, *[][]byte) {
		t.Helper()
		b, h := startBackend(t)
		var texts []string
		var images [][]byte
		h.mu.Lock()
		h.answer = func(op uint64, r *wire.Reader) []byte {
			switch op {
			case wire.CallSetClipboardText:
				texts = append(texts, r.String())
			case wire.CallSetClipboardImage:
				images = append(images, append([]byte(nil), r.Bytes()...))
			}
			return nil
		}
		h.mu.Unlock()
		return b.Clipboard(), h, &texts, &images
	}

	t.Run("empty data clears clipboard and invokes release callback", func(t *testing.T) {
		c, h, texts, images := setup(t)
		released := 0
		if err := c.WriteData(transfer.Data{}, false, func() { released++ }); err != nil {
			t.Fatalf("WriteData(empty) err = %v", err)
		}
		h.onUI(func() {})
		if released != 1 {
			t.Errorf("released = %d, want 1", released)
		}
		if !slices.Equal(*texts, []string{""}) || len(*images) != 0 {
			t.Errorf("texts=%q images=%d, want [\"\"] and 0", *texts, len(*images))
		}
	})

	t.Run("text and PNG writes text only and invokes release callback", func(t *testing.T) {
		c, h, texts, images := setup(t)
		released := 0
		d := transfer.New(transfer.NewItem(
			transfer.Bytes(transfer.PNG, pngBytes),
			transfer.Bytes(transfer.Text, []byte("hello")),
		))
		if err := c.WriteData(d, false, func() { released++ }); err != nil {
			t.Fatalf("WriteData err = %v", err)
		}
		h.onUI(func() {})
		if released != 1 {
			t.Errorf("released = %d, want 1", released)
		}
		if !slices.Equal(*texts, []string{"hello"}) || len(*images) != 0 {
			t.Errorf("texts=%q images=%d, want [\"hello\"] and 0", *texts, len(*images))
		}
	})

	t.Run("PNG only writes image and invokes release callback", func(t *testing.T) {
		c, h, texts, images := setup(t)
		released := 0
		d := transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngBytes)))
		if err := c.WriteData(d, false, func() { released++ }); err != nil {
			t.Fatalf("WriteData err = %v", err)
		}
		h.onUI(func() {})
		if released != 1 {
			t.Errorf("released = %d, want 1", released)
		}
		if len(*texts) != 0 || len(*images) != 1 || !bytes.Equal((*images)[0], pngBytes) {
			t.Errorf("texts=%q images=%v, want [] and [%x]", *texts, *images, pngBytes)
		}
	})

	t.Run("unsupported format returns ErrUnsupported without invoking release", func(t *testing.T) {
		c, h, texts, images := setup(t)
		released := 0
		d := transfer.New(transfer.NewItem(transfer.Bytes(transfer.HTML, []byte("<b>hi</b>"))))
		err := c.WriteData(d, false, func() { released++ })
		if !errors.Is(err, platform.ErrUnsupported) {
			t.Fatalf("WriteData(HTML) err = %v, want ErrUnsupported", err)
		}
		h.onUI(func() {})
		if released != 0 || len(*texts) != 0 || len(*images) != 0 {
			t.Errorf("released=%d texts=%q images=%d, want all zero", released, *texts, len(*images))
		}
	})

	t.Run("provider error is propagated without invoking release", func(t *testing.T) {
		c, h, texts, images := setup(t)
		boom := errors.New("provider failed")
		released := 0
		d := transfer.New(transfer.NewItem(transfer.Lazy(transfer.Text, func() ([]byte, error) {
			return nil, boom
		})))
		err := c.WriteData(d, false, func() { released++ })
		if !errors.Is(err, boom) {
			t.Fatalf("WriteData err = %v, want %v", err, boom)
		}
		h.onUI(func() {})
		if released != 0 || len(*texts) != 0 || len(*images) != 0 {
			t.Errorf("released=%d texts=%q images=%d, want all zero", released, *texts, len(*images))
		}
	})
}
