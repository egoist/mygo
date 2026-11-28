// Command edgeplay is the test window for GradedBlur: a translucent window
// with a scrolling column of cards under a header that paints nothing, so the
// content's own blur and fade can be judged against a dark desktop.
//
//	EDGE_SCROLL=700 EDGE_BLUR=10 EDGE_BAND=110 go run ./cmd/edgeplay
package main

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func envFloat(name string, def float32) float32 {
	if v := os.Getenv(name); v != "" {
		if f, err := strconv.ParseFloat(v, 32); err == nil {
			return float32(f)
		}
	}
	return def
}

// vibrancy is the window's material: acrylic by default, none for a window
// the desktop shows straight through.
func vibrancy() mygo.Vibrancy {
	if os.Getenv("EDGE_VIBRANCY") == "none" {
		return mygo.VibrancyNone
	}
	return mygo.VibrancyAcrylic
}

func main() {
	blur := envFloat("EDGE_BLUR", 10)
	band := envFloat("EDGE_BAND", 110)
	offset := envFloat("EDGE_SCROLL", 700)

	const w, h = 700, 720
	var scroll ui.ScrollState

	view := func(c *ui.Context) {
		if os.Getenv("EDGE_LIGHT") != "0" {
			c.SetTheme(ui.LightTheme())
		}
		// The scene's root paints the theme's background unless told not to:
		// without this the window is opaque however translucent the page is.
		if os.Getenv("EDGE_ROOT_TRANSPARENT") != "0" {
			c.Root().Background(ui.Transparent)
		}
		dark := c.Theme().Dark
		paper := ui.Hex("#ffffff")
		if dark {
			paper = ui.Hex("#262626")
		}
		// The mask: opaque where the blur is full, clear where the cards are
		// sharp. Its line runs down the scroll container, so the band is a
		// fraction of that container's height.
		top := float32(0)
		if h > 0 {
			top = band / h
		}
		mask := ui.LinearGradient{Angle: 180, From: ui.RGB(0, 0, 0), To: ui.Transparent, Start: 0, End: top}
		fade := ui.LinearGradient{Angle: 180, From: ui.Transparent, To: ui.RGB(0, 0, 0), Start: 0, End: top}
		ui.Box(c).Fill().Clip().
			Background(ui.Hex("#f5f5f5").Alpha(envFloat("EDGE_PAGE_ALPHA", 0.55))).
			Children(func() {
				body := ui.Scroll(c).Fill().TrackScroll(&scroll)
				body.GradedBlur(blur, mask).MaskLinearGradient(fade)
				body.Children(func() {
					ui.Column(c).FillWidth().Padding(76+24, 28, 40, 28).Gap(16).Children(func() {
						for i := 0; i < 24; i++ {
							i := i
							ui.Box(c).FillWidth().Height(190).Radius(14).Background(paper).
								Padding(20, 22).Children(func() {
								ui.Column(c).Gap(8).Children(func() {
									ui.Textf(c, "Card %d", i+1).FontSize(22).FontWeight(650).
										TextColor(c.Theme().Text)
									ui.Text(c, "The quick brown fox jumps over the lazy dog while the "+
										"cards slide under the header, blurred by their own pixels "+
										"and faded into the window's background.").
										FontSize(14).LineHeight(1.5).TextColor(c.Theme().Text)
								})
							})
						}
					})
				})
				// The header paints nothing: the cards dissolve under it.
				ui.Box(c).Absolute().Left(0).Right(0).Top(0).Height(76).Children(func() {
					ui.Row(c).FillWidth().Padding(24, 24).AlignItems(ui.Center).Gap(12).Children(func() {
						ui.Text(c, "All notes").FontSize(30).FontWeight(680).TextColor(c.Theme().Text)
						ui.Text(c, "24 notes").FontSize(13).TextColor(c.Theme().TextMuted)
					})
				})
			})
	}

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "edgeplay",
			Width:           w,
			Height:          h,
			X:               int(envFloat("EDGE_X", 20)),
			Y:               int(envFloat("EDGE_Y", 40)),
			Transparent:     true,
			Vibrancy:        vibrancy(),
			BackgroundColor: os.Getenv("EDGE_BG"),
			TitleBarStyle:   mygo.TitleBarHidden,
			TitleBarHeight:  44,
			Opacity:         float64(envFloat("EDGE_WINDOW_ALPHA", 1)),
			Content:         ui.View(view),
		})
		win.SetActiveAppearance(true)
		win.Show()
		go func() {
			if offset < 0 {
				return // scroll by hand
			}
			for i := 0; i < 10; i++ {
				time.Sleep(300 * time.Millisecond)
				mygo.RunOnMain(func() {
					scroll.Y = offset
					win.Invalidate()
				})
			}
		}()
		if path := os.Getenv("EDGE_CAPTURE"); path != "" {
			delay := time.Duration(envFloat("EDGE_CAPTURE_MS", 2500)) * time.Millisecond
			go func() {
				time.Sleep(delay)
				if png, err := win.CapturePage(); err == nil {
					_ = os.WriteFile(path, png, 0o644)
				}
				mygo.App.Exit(0)
			}()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	_ = fmt.Sprint
}
