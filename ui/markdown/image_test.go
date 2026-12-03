package markdown

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/ui"
)

const imageTestURL = "art/diagram.png"
const imageTestSource = "![Diagram](" + imageTestURL + ")"

func TestSetImageFirstFrame(t *testing.T) {
	red := color.RGBA{R: 240, G: 15, B: 30, A: 255}
	o := &Options{}
	o.SetImage(imageTestURL, markdownTestBitmap(red))
	first := ui.NewTester(func(c *ui.Context) { View(c, imageTestSource, o) }, 200, 120)
	second := ui.NewTester(func(c *ui.Context) { View(c, imageTestSource, o) }, 200, 120)
	checkMarkdownImage(t, first, red)
	checkMarkdownImage(t, second, red)

	// The cache belongs to the Options. A view with different Options
	// still shows its own placeholder for the same URL.
	other := ui.NewTester(func(c *ui.Context) { View(c, imageTestSource, &Options{}) }, 200, 120)
	if !other.HasText("Diagram") {
		t.Fatal("an independent view did not show the image description")
	}
}

func TestSetImageReplacesPendingLoad(t *testing.T) {
	red := color.RGBA{R: 240, G: 15, B: 30, A: 255}
	blue := color.RGBA{R: 15, G: 30, B: 240, A: 255}
	loaded := markdownTestBitmap(blue)
	started := make(chan string, 2)
	release := make(chan struct{})
	ctx := t.Context()
	o := &Options{LoadImage: func(url string) (ui.ImageSource, error) {
		started <- url
		select {
		case <-release:
		case <-ctx.Done():
		}
		return loaded, nil
	}}
	tt := ui.NewTester(func(c *ui.Context) { View(c, imageTestSource, o) }, 200, 120)
	if got := wait.For(t, "the initial image load", started); got != imageTestURL {
		t.Fatalf("loader asked for %q, want %q", got, imageTestURL)
	}
	if !tt.HasText("Diagram") {
		t.Fatal("the image description did not show while loading")
	}
	o.SetImage(imageTestURL, markdownTestBitmap(red))
	tt.Frame()
	checkMarkdownImage(t, tt, red)

	if tt.FramePending() {
		t.Fatal("the view did not settle while the first image load was blocked")
	}
	close(release)
	wait.Until(t, "the older load to request a frame", tt.FramePending)
	tt.Frame()
	checkMarkdownImage(t, tt, red)

	o.SetImage(imageTestURL, nil)
	tt.Frame()
	if got := wait.For(t, "another load after removing the image", started); got != imageTestURL {
		t.Fatalf("loader asked for %q after removal, want %q", got, imageTestURL)
	}
	wait.Until(t, "the replacement load to fill its entry", func() bool {
		v, ok := o.images.Load(imageTestURL)
		if !ok {
			return false
		}
		e := v.(*imageEntry)
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.src == loaded
	})
	tt.Frame()
	checkMarkdownImage(t, tt, blue)
}

func markdownTestBitmap(fill color.RGBA) *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, 36, 24))
	draw.Draw(img, img.Bounds(), image.NewUniform(fill), image.Point{}, draw.Src)
	return ui.NewBitmap(img)
}

func checkMarkdownImage(t *testing.T, tt *ui.Tester, want color.RGBA) {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleImage, "Diagram")
	if !ok {
		t.Fatal("no image named Diagram in the accessibility tree")
	}
	b := a.Bounds
	img := tt.Image()
	// Testers start at their platform's scale. Bounds are in DIPs.
	scale := float32(img.Bounds().Dx()) / 200
	x, y := int((b.X+b.W/2)*scale), int((b.Y+b.H/2)*scale)
	if got := img.RGBAAt(x, y); got != want {
		t.Errorf("image center at (%d, %d) = %v, want %v", x, y, got, want)
	}
}
