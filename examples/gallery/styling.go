package main

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/internal/text"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	header     = ui.Style{Padding: s.Pad(6, 0), Gap: 1}
	accented   = ui.Style{Direction: s.Horizontal, Padding: s.Pad(8, 12), Gap: 8, Background: s.Palette.Surface}
	dashed     = ui.Style{Height: 56, Radius: 8, BorderWidth: 2, BorderStyle: s.Dashed, BorderColor: s.Palette.TextMuted, Align: s.Center, Justify: s.Center}
	sides      = ui.Style{Padding: s.Pad(8, 12), Borders: s.Pad(0, 0, 2, 4), BorderColor: s.Palette.Accent, Background: s.Palette.Surface}
	fillSwatch = ui.Style{Grow: 1, Height: 56, Radius: 8, Align: s.Center, Justify: s.Center}
	spinner    = ui.Style{Width: 28, Height: 28, Radius: 14, Borders: s.Pad(3, 0, 0, 0), BorderColor: s.Palette.Accent}
	fillBar    = ui.Style{Height: 30, Padding: s.Pad(0, 10), Radius: 6, Justify: s.Center}
	onFill     = ui.Style{FontSize: 12, FontWeight: s.Bold, TextColor: s.RGB(255, 255, 255)}
	easeRow    = ui.Style{Direction: s.Horizontal, Height: 18, Align: s.Center}
	easeName   = ui.Style{FontSize: 12, Width: 70, TextColor: s.Palette.TextMuted}
	easeLane   = ui.Style{Grow: 1, Height: 18}
	ball       = ui.Style{Position: s.Absolute, Width: 18, Height: 18, Radius: 9, Background: s.Palette.Accent}
	layoutSq   = ui.Style{Width: 28, Height: 28, Radius: 6, Background: s.Palette.Surface, Align: s.Center, Justify: s.Center}
	price      = ui.Style{FontSize: 28, FontWeight: s.Bold}
	scrolls    = ui.Style{Height: 150, Radius: 6, BorderWidth: 1, BorderColor: s.Palette.Border, Overflow: s.ScrollBoth}
	cells      = ui.Style{Padding: s.Pad(6), Gap: 4}
	cellRow    = ui.Style{Direction: s.Horizontal, Gap: 4}
	cursorEx   = ui.Style{Padding: s.Pad(6, 10), Radius: 6, Background: s.Palette.Surface}
	wrapped    = ui.Style{Direction: s.Horizontal, Gap: 6, Wrap: true}
	gridCell   = ui.Style{Padding: s.Pad(8, 10), Radius: 6, Background: s.Palette.Surface}
	gridTracks = ui.Style{Columns: s.Tracks(s.FitContent(), s.Fr(1), s.Fr(1)), Gap: 6}
	// A row whose actions show while it is hovered or holds the focus, and
	// a field lit while its input does: group styles, with no binding.
	fileRow = ui.Style{Direction: s.Horizontal, Align: s.Center, Gap: 6, Padding: s.Pad(4, 8), Radius: 6,
		Hover: &ui.Style{Background: s.Palette.SurfaceHover}}
	rowActions = ui.Style{Direction: s.Horizontal, Gap: 4, Opacity: s.Frac(0),
		GroupHover: &ui.Style{Opacity: s.Frac(1)}, GroupFocusWithin: &ui.Style{Opacity: s.Frac(1)},
		Transition: &ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}}}
	litField = ui.Style{Gap: 4, Padding: s.Pad(8), Radius: 8, BorderWidth: 1, BorderColor: s.Palette.Border,
		FocusWithin: &ui.Style{BorderColor: s.Palette.Accent}}
	fieldCaption = ui.Style{FontSize: 12, TextColor: s.Palette.TextMuted, GroupFocusWithin: &ui.Style{TextColor: s.Palette.Accent}}
)

// gradientBar draws a bar filled with g, with label on it.
func gradientBar(label string, g ui.LinearGradient) {
	ui.Row().Style(fillBar).Draw(func(p *ui.Painter, r ui.Rect) {
		var path ui.Path
		roundRect(&path, r, 6)
		p.FillPathGradient(&path, g)
	}).Children(func() { ui.Text(label).Style(onFill) })
}

// roundRect adds r with its corners rounded by radius to p, as CSS rounds
// them.
func roundRect(p *ui.Path, r ui.Rect, radius float32) {
	const k = 1 - 0.5522847498
	x, y, w, h := r.X, r.Y, r.W, r.H
	p.MoveTo(x+radius, y).LineTo(x+w-radius, y).CubeTo(x+w-radius*k, y, x+w, y+radius*k, x+w, y+radius).
		LineTo(x+w, y+h-radius).CubeTo(x+w, y+h-radius*k, x+w-radius*k, y+h, x+w-radius, y+h).
		LineTo(x+radius, y+h).CubeTo(x+radius*k, y+h, x, y+h-radius*k, x, y+h-radius).
		LineTo(x, y+radius).CubeTo(x, y+radius*k, x+radius*k, y, x+radius, y).Close()
}

func (g *gallery) styling() {
	ui.Text("Borders, gradients, text decorations, motion along easings, and layout.").Style(muted)
	columns(func() {
		card("Borders", func() {
			ui.Column().Style(header).Children(func() {
				ui.Text("A header with a line below").Style(bold)
				ui.Divider()
			})
			ui.Row().Style(accented).Children(func() {
				ui.Box().Style(ui.Style{Width: 4, Background: s.Palette.Accent, AlignSelf: s.Stretch})
				ui.Text("A note with an accent on its left")
			})
			ui.Column().Style(dashed).Children(func() { ui.Text("Dashed, as a place to drop files").Style(muted) })
			ui.Row().Style(sides).Children(func() { ui.Text("A border of its own on each side: 4 on the left, 2 below") })
		})
	},
		func() {
			card("Fills", func() {
				blue, yellow := s.Hex("#2563eb"), s.Hex("#facc15")
				gradientBar("sRGB", ui.LinearGradient{From: blue, To: yellow, Angle: 90})
				gradientBar("Oklab", ui.LinearGradient{From: blue, To: yellow, Angle: 90, Oklab: true})
				gradientBar("Stops at 40% and 60%", ui.LinearGradient{From: blue, To: yellow, Angle: 90, Start: 0.4, End: 0.6})
				ui.Row().Style(ui.Style{Direction: s.Horizontal, Gap: 8}).Children(func() {
					ui.Box().Style(fillSwatch.With(ui.Style{Gradient: &ui.LinearGradient{From: blue, To: yellow, Angle: 135}})).
						Children(func() { ui.Text("Linear").Style(onFill) })
					ui.Box().Style(fillSwatch.With(ui.Style{Gradient: &ui.RadialGradient{Stops: []ui.GradientStop{{Color: yellow, At: 0}, {Color: blue, At: 1}}}})).
						Children(func() { ui.Text("Radial").Style(onFill) })
					ui.Box().Style(fillSwatch.With(ui.Style{Background: blue, Gradient: &ui.Stripes{Color: s.RGBA(0, 0, 0, 0.18), Width: 6, Gap: 10, Angle: 45}})).
						Children(func() { ui.Text("Stripes").Style(onFill) })
				})
			})
		},
		func() {
			card("Text decorations", func() {
				ui.RichText(func() {
					ui.Text("Search results ")
					ui.Text("stand out").Style(ui.Style{Background: s.RGBA(250, 204, 21, 0.45)})
					ui.Text(" with a background.")
				})
				ui.Text("Underlined").Style(ui.Style{Underline: true})
				ui.Text("Struck through").Style(ui.Style{Strikethrough: true})
				ui.Text(strings.Repeat("A line cut with an ellipsis. ", 4)).Style(noWrap)
				ui.Text("Misspeled, in a wave").Style(ui.Style{WavyUnderline: true, DecorationColor: s.Palette.Danger})
				ui.Text("Dotted, as a term with a definition").Style(ui.Style{DottedUnderline: true})
				ui.Text("Thick, in the accent, set apart").Style(ui.Style{Underline: true, DecorationColor: s.Palette.Accent,
					DecorationThickness: 2, UnderlineOffset: 3})
			})
		},
		func() { g.easings() },
		func() {
			card("Layout", func() {
				ui.Row().Style(wrapped).Children(func() {
					for _, s := range []string{"1", "2", "3"} {
						ui.Box().Style(layoutSq).Children(func() { ui.Text(s) })
					}
					ui.Spacer()
					ui.Text("Spacer pushes to the end").Style(small)
				})
				ui.Row().Style(wrapped.With(ui.Style{Align: s.End})).Children(func() {
					ui.Text("$42").Style(price)
					ui.Text("/month").Style(muted)
					ui.Spacer()
					ui.Text("Align End lines up the bottoms").Style(small)
				})
				ui.Row().Style(wrapped).Children(func() {
					ui.Text("Inbox")
					ui.Text("3").Style(ui.Style{FontSize: 10, FontWeight: s.Bold, Padding: s.Pad(1, 5), Radius: 8,
						Background: s.Palette.Danger, TextColor: s.RGB(255, 255, 255), Pose: s.Pose{Y: -6}})
					ui.Text("a pose moves a badge up").Style(small)
				})
			})
		},
		func() {
			card("Scrolling both ways", func() {
				ui.Box().Style(scrolls).Children(func() {
					ui.Column().Style(cells).Children(func() {
						for y := range 12 {
							ui.Row().Style(cellRow).Children(func() {
								for x := range 16 {
									ui.Box().Style(ui.Style{Width: 56, Height: 28, NoShrink: true, Radius: 4, Align: s.Center, Justify: s.Center,
										Background: s.Palette.Accent.Alpha(0.08 + 0.6*float32(x)/16*float32(y)/12)}).Children(func() {
										ui.Text(string(rune('A'+x)) + itoa(y+1)).Style(ui.Style{FontSize: 11})
									})
								}
							})
						}
					})
				})
			})
		},
		func() {
			card("Cursors", func() {
				ui.Row().Style(wrapped).Children(func() {
					for _, k := range []struct {
						name   string
						cursor s.Cursor
					}{{"ResizeColumn", s.CursorResizeColumn}, {"ResizeRow", s.CursorResizeRow}, {"Copy", s.CursorCopy},
						{"Alias", s.CursorAlias}, {"ContextMenu", s.CursorContextMenu}, {"None", s.CursorNone}} {
						ui.Box().Style(cursorEx.With(ui.Style{Cursor: k.cursor})).Children(func() { ui.Text(k.name).Style(ui.Style{FontSize: 12}) })
					}
				})
			})
		},
		func() {
			card("Group states", func() {
				ui.Text("A row's actions show while the row is hovered or holds the focus").Style(small)
				for _, name := range []string{"Report.pdf", "Budget.numbers", "Notes.txt"} {
					ui.Row().Group().Style(fileRow).Children(func() {
						ui.Text(name).Style(ui.Style{Grow: 1})
						ui.Row().Style(rowActions).Children(func() {
							ui.Button("Rename").Style(ui.Style{FontSize: 12})
							ui.Button("Delete").Style(ui.Style{FontSize: 12})
						})
					})
				}
				ui.Column().Group().Style(litField).Children(func() {
					ui.Text("Lit while its input has the focus").Style(fieldCaption)
					ui.TextInput(g.groupDraft).Placeholder("Type here")
				})
			})
		},
		func() {
			card("Grid", func() {
				cell := func(label string, st ui.Style) {
					ui.Box().Style(gridCell.With(st)).Children(func() { ui.Text(label).Style(ui.Style{FontSize: 12}) })
				}
				ui.Box().Style(gridTracks).Children(func() {
					cell("ColumnSpan: -1", ui.Style{ColumnSpan: -1, Background: s.Palette.Accent, TextColor: s.Palette.AccentText})
					cell("FitContent", ui.Style{RowSpan: 2})
					cell("Fr(1)", ui.Style{})
					cell("Fr(1)", ui.Style{})
					cell("ColumnSpan: 2", ui.Style{ColumnSpan: 2, JustifySelf: s.Center})
				})
			})
		},
	)
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// easings moves a ball along each easing, by its pose: a Transition
// animates it, painting each frame.
func (g *gallery) easings() {
	card("Motion", func() {
		eased := ui.NewSignal(false)
		ui.Button("Move along each easing").OnClick(func() { eased.Set(!eased.Peek()) })
		for _, e := range []struct {
			name string
			ease ui.Easing
		}{{"Linear", ui.Linear}, {"EaseIn", ui.EaseIn}, {"EaseOut", ui.EaseOut}, {"EaseInOut", ui.EaseInOut}} {
			move := &ui.Transition{Animation: ui.Animation{Duration: 900 * time.Millisecond, Ease: e.ease}, Pose: true}
			ui.Row().Style(easeRow).Children(func() {
				ui.Text(e.name).Style(easeName)
				ui.Box().Style(easeLane).Children(func() {
					ui.Box().Style(func() ui.Style {
						st := ball.With(ui.Style{Transition: move})
						if eased.Get() {
							// Across the lane, less the ball.
							st.Pose = s.Pose{XPercent: 900}
						}
						return st
					})
				})
			})
		}
		// A value that loops, turning a spinner once a second.
		turn := ui.Loop(time.Second, ui.Linear)
		ui.Row().Style(ui.Style{Direction: s.Horizontal, Gap: 10, Align: s.Center}).Children(func() {
			ui.Box().Label("Turning").Style(func() ui.Style {
				return spinner.With(ui.Style{Pose: s.Pose{Rotate: turn.Get() * 360}})
			})
			ui.Text("Loop turns it, once a second").Style(small)
		})
	})
}

var (
	canvas   = ui.Style{Height: 320, Radius: 10, Background: s.Palette.Surface}
	iconRow  = ui.Style{Direction: s.Horizontal, Gap: 14, Align: s.Center}
	gold     = s.RGB(245, 180, 0)
	drawnFor = ui.Style{FontSize: 14}
)

func (g *gallery) drawing() {
	c := ui.Current()
	ui.Text("Element.Draw paints with rectangles, shadows, paths and text. This drawing moves with the time of each frame, which paints it again and makes nothing.").Style(muted)
	var caption *text.Layout
	ui.Box().Style(canvas).Label("Drawing").Draw(func(p *ui.Painter, r ui.Rect) {
		t := p.Theme()
		p.AnimationFrame()
		phase := float64(p.Now().UnixMilli()%4000) / 4000 * 2 * math.Pi
		// Bars.
		for i := range 12 {
			h := float32(60 + 50*math.Sin(phase+float64(i)*0.6))
			x := r.X + 24 + float32(i)*28
			p.Fill(ui.Rect{X: x, Y: r.Y + r.H - 24 - h, W: 18, H: h}, t.Accent.Alpha(0.35+0.05*float32(i)), 4)
		}
		// A sine wave.
		var wave ui.Path
		for i := 0; i <= 100; i++ {
			x := r.X + 380 + float32(i)*3
			y := r.Y + r.H/2 + float32(60*math.Sin(phase*2+float64(i)/12))
			if i == 0 {
				wave.MoveTo(x, y)
			} else {
				wave.LineTo(x, y)
			}
		}
		p.StrokePath(&wave, 3, t.Danger)
		var dot ui.Path
		dot.Circle(r.X+r.W-70, r.Y+70, 36)
		p.FillPath(&dot, t.Accent)
		if caption == nil {
			caption = ui.ShapeText("Animated at the display's rate", drawnFor, 0)
		}
		p.Text(caption, r.X+24, r.Y+20, t.Text)
	})
	card("Vector images", func() {
		ui.Text("SVGs stay sharp at any size: icons in the color of the text, pictures in their own colors.").Style(muted)
		ui.Row().Style(iconRow).Children(func() {
			for _, size := range []float32{16, 24, 40} {
				ui.Icon(starIcon).Style(ui.Style{FontSize: size, TextColor: gold})
			}
			// A button lays out its children in a row.
			ui.PrimaryButton("").Label("Done").OnClick(func() { c.Toast("Done") }).Children(func() {
				ui.Icon(checkIcon)
				ui.Text("Done").Style(noWrap)
			})
			ui.Image(badge).Style(ui.Style{Width: 64, Height: 64, TextColor: gold})
			ui.Image(badge).Style(ui.Style{Width: 32, Height: 32, TextColor: gold})
		})
	})
}
