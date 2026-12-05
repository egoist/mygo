// Gallery tours MyGo's own user interface toolkit: a window drawn on the
// GPU from Go, without a web page. It shows the widgets, text editing,
// a list of ten thousand rows with context menus, a chat of messages of
// every height, charts, Markdown, rich text, styling, custom drawing,
// overlays, motion, file drops, updates from other goroutines, and
// languages. Its pages are paths of a router, with a history.
//
//	go run ./examples/gallery
package main

import (
	"fmt"
	"log"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
)

// gallery is the window's state, in signals: what more than a page shows,
// or what outlives a page. A page's own state is made by the page, which
// the router keeps while it is near the page shown.
type gallery struct {
	win *mygo.Window
	// router shows the pages: "/overview", "/list", and a row of the list,
	// "/list/42".
	router  *ui.Router
	palette *command.State
	// drawnMenus draws every menu of the window in it, with the theme's
	// look: context menus and menu buttons'.
	drawnMenus *ui.Signal[bool]
	// rtl lays the gallery out right to left, as an app in Arabic or
	// Hebrew is.
	rtl *ui.Signal[bool]
	// sectionsOpen are which sections of the sidebar show.
	sectionsOpen [2]*ui.Signal[bool]
	// dialog is the modal dialog the Overlays page and Enter in the Text
	// page's email field open.
	dialog *ui.Signal[bool]
	// samples and now are the live data a goroutine updates every second.
	samples *ui.Signal[[]float64]
	now     *ui.Signal[time.Time]
	// starred are the rows of the list starred, on the List page and a
	// row's own.
	starred *ui.Set[int]
	// language is the language chosen on the Languages page, "" for the
	// system's.
	language *ui.Signal[string]
	// groupDraft is the text of the Styling page's field lit by its group.
	groupDraft *ui.Signal[string]
}

func newGallery(start string) *gallery {
	return &gallery{
		router:       ui.NewRouter(start),
		palette:      command.NewState(),
		drawnMenus:   ui.NewSignal(false),
		rtl:          ui.NewSignal(false),
		sectionsOpen: [2]*ui.Signal[bool]{ui.NewSignal(true), ui.NewSignal(true)},
		dialog:       ui.NewSignal(false),
		samples:      ui.NewSignalFunc[[]float64](nil, nil),
		now:          ui.NewSignal(time.Now()),
		starred:      ui.NewSet[int](),
		language:     ui.NewSignal(""),
		groupDraft:   ui.NewSignal(""),
	}
}

func inc(n int) int { return n + 1 }
func dec(n int) int { return n - 1 }

var pages = []string{"Overview", "Controls", "Text", "Rich Text", "List", "Charts", "Markdown", "Styling", "Drawing", "Glass", "Overlays", "Motion", "Languages"}

// hsl returns the color of hue h in degrees, saturation s and lightness l.
func hsl(h, st, l float64) s.Color {
	c := (1 - math.Abs(2*l-1)) * st
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g = c, x
	case h < 120:
		r, g = x, c
	case h < 180:
		g, b = c, x
	case h < 240:
		g, b = x, c
	case h < 300:
		r, b = x, c
	default:
		r, b = c, x
	}
	return s.RGB(uint8((r+m)*255), uint8((g+m)*255), uint8((b+m)*255))
}

// message is a message of the chat on the List page; ids grow with time,
// below zero for those loaded later from before.
type message struct {
	id   int
	text string
	mine bool
}

// day returns the day of a message, 12 a day, 0 for today's.
func (m message) day() int {
	if m.id < 0 {
		return (m.id-11)/12 - 16
	}
	return m.id/12 - 16
}

// chatLines are what the messages of the chat say.
var chatLines = []string{
	"Did the list keep its place?",
	"Yes.",
	"It measures each message as it shows, and estimates the others from those it measured.",
	"So a message of ten lines and one of a single word scroll the same.",
	"Load the older ones: the messages in view stay where they are.",
	"Nice!",
	"Scroll up a little and the date of the day you are in stays at the top, until the next day pushes it away.",
	"And at the end, new messages keep coming into view, unless you scrolled up to read.",
	"Then a button takes you back to the latest.",
	"What about a million messages?",
	"Its offsets are float64, so they scroll by fractions of a DIP all the same.",
	"👍",
	"The rows it builds are only those in view, and a few beyond for Tab.",
	"Lunch?",
	"Sure, in ten minutes.",
}

// makeMessage makes up message id, of one to three lines of the chat.
func makeMessage(id int) message {
	r := uint32(id) * 2654435761
	var lines []string
	for k := range 1 + int((r>>3)%5)/2 {
		lines = append(lines, chatLines[(int(r>>9)+k*4)%len(chatLines)])
	}
	return message{id: id, text: strings.Join(lines, " "), mine: r%3 == 0}
}

// icon parses the shapes of a 24×24 stroked icon, drawn in currentColor
// as icon sets draw them.
func icon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

// The icons of the pages, and two for buttons.
var (
	pageIcons = map[string]*ui.SVG{
		"Overview":  icon(`<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>`),
		"Controls":  icon(`<path d="M4 7h10M18 7h2M4 17h2M10 17h10"/><circle cx="16" cy="7" r="2"/><circle cx="8" cy="17" r="2"/>`),
		"Text":      icon(`<path d="M5 6V5h14v1M12 5v14M9 19h6"/>`),
		"Rich Text": icon(`<path d="M6 4h6a4 4 0 0 1 0 8H6zM6 12h7a4 4 0 0 1 0 8H6z"/>`),
		"List":      icon(`<path d="M9 6h11M9 12h11M9 18h11M4 6h.01M4 12h.01M4 18h.01"/>`),
		"Charts":    icon(`<path d="M3 3v18h18"/><path d="M8 17v-5M13 17V8M18 17v-8"/>`),
		"Markdown":  icon(`<rect x="2.5" y="5" width="19" height="14" rx="2"/><path d="M6 15V9l2.5 3L11 9v6M15.5 9v6M13.5 13l2 2 2-2"/>`),
		"Styling":   icon(`<path d="M12 21a9 9 0 1 1 9-9c0 2.5-2 3.5-3.5 3.5H16a2 2 0 0 0-1.5 3.3c.4.5.4 2.2-2.5 2.2z"/><circle cx="7.5" cy="11" r="1"/><circle cx="11" cy="7" r="1"/><circle cx="16" cy="8.5" r="1"/>`),
		"Drawing":   icon(`<path d="M15 5l4 4M4 20l1-4.5L16.5 4a2.1 2.1 0 0 1 3 3L8 18.5z"/>`),
		"Glass":     icon(`<rect x="3" y="6" width="18" height="12" rx="6"/><path d="M7 10.5a3 3 0 0 1 2.5-1.5"/>`),
		"Overlays":  icon(`<path d="M12 3 3 8l9 5 9-5z"/><path d="m3 13 9 5 9-5"/>`),
		"Motion":    icon(`<path d="M3 12h4M5 7h6M5 17h6"/><circle cx="16" cy="12" r="5"/>`),
		"Languages": icon(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/>`),
	}
	starIcon    = icon(`<path d="M12 3l2.7 5.6 6.1.9-4.4 4.3 1 6.1-5.4-2.9-5.4 2.9 1-6.1L3.2 9.5l6.1-.9z"/>`)
	checkIcon   = icon(`<path d="M20 6 9 17l-5-5"/>`)
	chevronIcon = icon(`<path d="m6 9 6 6 6-6"/>`)
	dotsIcon    = icon(`<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>`)
	loaderIcon  = icon(`<path d="M21 12a9 9 0 1 1-6.2-8.6"/>`)
	playIcon    = icon(`<path d="M7 4.5v15l12-7.5z"/>`)
	pauseIcon   = icon(`<path d="M8 5v14M16 5v14"/>`)
	// A picture in its own colors: gradients, a clip path, and a dot in
	// currentColor.
	badge = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 120">
	<defs>
		<linearGradient id="bg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#6366f1"/><stop offset="1" stop-color="#ec4899"/></linearGradient>
		<radialGradient id="glow" cx=".35" cy=".3" r=".6"><stop offset="0" stop-color="#fff" stop-opacity=".55"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></radialGradient>
		<clipPath id="round"><rect width="120" height="120" rx="28"/></clipPath>
	</defs>
	<g clip-path="url(#round)"><rect width="120" height="120" fill="url(#bg)"/><circle cx="42" cy="36" r="60" fill="url(#glow)"/></g>
	<path d="M34 78 60 34l26 44z" fill="none" stroke="#fff" stroke-width="9" stroke-linejoin="round"/>
	<circle cx="60" cy="64" r="7" fill="currentColor"/>
</svg>`))
)

// pagePath returns the path of a page, and pageOf the page of a path.
func pagePath(page string) string { return "/" + strings.ReplaceAll(strings.ToLower(page), " ", "-") }

func pageOf(path string) string {
	for _, p := range pages {
		if path == pagePath(p) || strings.HasPrefix(path, pagePath(p)+"/") {
			return p
		}
	}
	return ""
}

// The looks the pages share.
var (
	window   = ui.Style{Direction: s.Horizontal, Width: s.Fill, Height: s.Fill, Align: s.Stretch}
	mainPane = ui.Style{Grow: 1, MinWidth: s.Px(0)}
	pageBody = ui.Style{Grow: 1, Padding: s.Pad(12, 32, 28), Gap: 18}
	title    = ui.Style{FontSize: 26, FontWeight: s.Bold}
	muted    = ui.Style{TextColor: s.Palette.TextMuted}
	small    = ui.Style{FontSize: 12, TextColor: s.Palette.TextMuted}
	bold     = ui.Style{FontWeight: s.Bold}
	noWrap   = ui.Style{NoWrap: true, MaxLines: 1}
	grow     = ui.Style{Grow: 1}
	row      = ui.Style{Direction: s.Horizontal, Gap: 8, Align: s.Center}
	wrapRow  = ui.Style{Direction: s.Horizontal, Gap: 16, Align: s.Start, Wrap: true}
	mono     = ui.Style{Font: "monospace"}
	cardLook = ui.Style{Padding: s.Pad(18), Gap: 12, Radius: 10, Background: s.Palette.Background, BorderWidth: 1,
		BorderColor: s.Palette.Border, Shadow: s.Shadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.06)}}
	cardTitle = ui.Style{FontSize: 15, FontWeight: s.Bold}
	twoUp     = ui.Style{Direction: s.Horizontal, Gap: 16, Align: s.Start}
	half      = ui.Style{MinWidth: s.Px(0)}
	cardGrid  = ui.Style{Columns: s.Repeat(2, s.Fr(1)), Gap: 16, Align: s.Start}
)

// card is a box of a page, under a title: its look is the box's own
// style, which a page's Style, as a width, merges over.
func card(title string, body func()) ui.Element {
	return ui.Column().BaseStyle(cardLook).Children(func() {
		if title != "" {
			ui.Text(title).Style(cardTitle)
		}
		body()
	})
}

// columns lays cards out two by two, in a grid of two columns.
func columns(cards ...func()) {
	ui.Box().Style(cardGrid).Children(func() {
		for _, fn := range cards {
			ui.Column().Style(half).Children(fn)
		}
	})
}

func (g *gallery) view() {
	c := ui.Current()
	ui.Effect(func() {
		if g.drawnMenus.Get() {
			c.SetMenuPresentation(ui.PopoverMenus)
		} else {
			c.SetMenuPresentation(ui.SystemMenus)
		}
	})
	root := ui.Row().Style(window)
	ui.Effect(func() {
		d := ui.LeftToRight
		if g.rtl.Get() {
			d = ui.RightToLeft
		}
		root.Direction(d)
	})
	root.Children(func() {
		g.sidebar()
		ui.Column().Style(mainPane).Children(func() {
			g.toolbar()
			// The pages, which keep their place in the history: back on one,
			// it is scrolled where it was.
			g.router.View(func(r *ui.Route) {
				ui.ScrollView().Style(pageBody).Children(func() { g.page(r) })
			})
		})
	})
	g.modal()
	g.commandPalette()
	// Ctrl+1…9 (Cmd on macOS) switch to the first nine pages.
	for i, p := range pages[:9] {
		ui.Shortcut(ui.Cmd, ui.Key1+ui.Key(i), func() { g.router.Push(pagePath(p)) })
	}
}

// page makes the page of route r.
func (g *gallery) page(r *ui.Route) {
	if r.Match("/list/{row}") {
		g.listRow(r)
		return
	}
	page := pageOf(r.Path())
	if page == "" {
		r.Title("Not found")
		ui.Text("Not found").Style(title)
		return
	}
	r.Title(page)
	ui.Text(page).Style(title)
	switch page {
	case "Overview":
		g.overview()
	case "Controls":
		g.controls()
	case "Text":
		g.text()
	case "Rich Text":
		g.richText()
	case "List":
		g.list()
	case "Charts":
		g.charts()
	case "Markdown":
		g.markdownPage()
	case "Styling":
		g.styling()
	case "Drawing":
		g.drawing()
	case "Glass":
		g.glassPage()
	case "Overlays":
		g.overlays()
	case "Motion":
		g.motion()
	case "Languages":
		g.languages()
	}
}

var (
	toolbarStyle = ui.Style{Padding: s.Pad(8, 24, 0)}
	toggleOn     = ui.Style{Checked: &ui.Style{Background: s.Palette.Accent.Alpha(0.18)}}
)

// toolbar goes back and forward in the history of the pages, and shows
// the path of the page: Cmd+[ and Cmd+] on macOS, Alt+Left and Alt+Right
// elsewhere, and a mouse's side buttons, go back and forward too.
func (g *gallery) toolbar() {
	ui.Toolbar(func() {
		ui.BackButton(g.router)
		ui.ForwardButton(g.router)
		path := ui.NewMemoFunc(func() []string {
			p := g.router.Path()
			page := pageOf(p)
			path := []string{page}
			if row := strings.TrimPrefix(p, pagePath(page)+"/"); row != p {
				path = append(path, "Row "+row)
			}
			return path
		}, nil)
		ui.Breadcrumbs(path, func(int) { g.router.Push(pagePath(pageOf(g.router.Path()))) }).Label("Path")
		ui.Spacer()
		ui.Button("Go to page…").OnClick(func() { g.palette.Open.Set(true) })
		ui.Button("Drawn menus").Style(toggleOn).Checked(g.drawnMenus).
			Tooltip("Draw every menu in the window, with the theme's look, rather than the system's").
			OnClick(func() { g.drawnMenus.Set(!g.drawnMenus.Peek()) })
		ui.Button("Right to left").Style(toggleOn).Checked(g.rtl).
			Tooltip("Lay the gallery out right to left").
			OnClick(func() { g.rtl.Set(!g.rtl.Peek()) })
	}).Label("Navigation").Style(toolbarStyle)
}

var (
	field = ui.Style{Direction: s.Horizontal, Gap: 12}
	label = ui.Style{TextColor: s.Palette.TextMuted, Width: 80}
	box   = ui.Style{MaxWidth: 420}
	links = ui.Style{Direction: s.Horizontal, Gap: 16}
)

// listRow shows a row of the list, from the List page: the arrows in the
// toolbar, or the side buttons of a mouse, go back to the list as it was.
func (g *gallery) listRow(r *ui.Route) {
	n, err := strconv.Atoi(r.Param("row"))
	if err != nil || n < 0 || n >= 10000 {
		r.Title("Not found")
		ui.Text("Not found").Style(title)
		return
	}
	r.Title(fmt.Sprintf("Row %d", n))
	ui.Text(fmt.Sprintf("Row %d", n)).Style(title)
	card("", func() {
		for _, f := range []struct {
			label string
			value int
		}{{"Square", n * n}, {"Cube", n * n * n}} {
			ui.Row().Style(field).Children(func() {
				ui.Text(f.label).Style(label)
				ui.Textf("%d", f.value).Style(mono)
			})
		}
		starred := ui.NewSignal(g.starred.PeekHas(n))
		ui.Watch(starred.Get, func(on, _ bool) { g.starred.Set(n, on) })
		ui.Checkbox(starred, "Starred")
	}).Style(box)
	// Links to paths go there in the router, relative to the page as on
	// the web.
	ui.Row().Style(links).Children(func() {
		if n > 0 {
			ui.Link("← Previous row", strconv.Itoa(n-1))
		}
		if n < 9999 {
			ui.Link("Next row →", strconv.Itoa(n+1))
		}
		ui.Link("All rows", "/list")
	})
}

var (
	side      = ui.Style{Width: 200, Padding: s.Pad(16, 0), Background: s.Palette.Surface, NoShrink: true}
	sideTitle = ui.Style{FontSize: 13, FontWeight: s.Bold, TextColor: s.Palette.TextMuted, Padding: s.Pad(4, 20, 6)}
	sideList  = ui.Style{Grow: 1, Background: s.Transparent}
	clock     = ui.Style{FontSize: 12, TextColor: s.Palette.TextMuted, Padding: s.Pad(0, 20)}
)

// sidebar chooses the pages, in two sections that hide and show; the
// arrows choose among them while the sidebar has the focus. It follows
// the router, as the history goes back and forth.
func (g *gallery) sidebar() {
	page := ui.NewSignal(pageOf(ui.Untrack(g.router.Path)))
	ui.Watch(g.router.Path, func(path, _ string) { page.Set(pageOf(path)) })
	ui.Watch(page.Get, func(p, _ string) {
		if p != "" && pageOf(g.router.Path()) != p {
			g.router.Push(pagePath(p))
		}
	})
	ui.Column().Style(side).Children(func() {
		ui.Text("MyGo UI").Style(sideTitle)
		ui.Sidebar(page, func() {
			for k, section := range []struct {
				title string
				pages []string
			}{{"Widgets", pages[:6]}, {"Look", pages[6:]}} {
				ui.SidebarSection(section.title, g.sectionsOpen[k], func() {
					for _, p := range section.pages {
						item := ui.SidebarItem(p, pageIcons[p], p)
						if p == "List" {
							item.Children(func() { ui.Badge("10k") })
						}
					}
				})
			}
		}).Label("Pages").Style(sideList)
		ui.Text(func() string { return g.now.Get().Format("15:04:05") }).Style(clock)
	})
}

var (
	counterText = ui.Style{FontSize: 40, FontWeight: s.Bold}
	square      = ui.Style{Width: 44}
	spark       = ui.Style{Width: 260, Height: 80, Radius: 6, Background: s.Palette.Surface}
	note        = ui.Style{MaxWidth: 260, TextColor: s.Palette.TextMuted}
	dropZone    = ui.Style{Width: 260, Height: 80, Padding: s.Pad(8, 12), Gap: 2, Radius: 6, Background: s.Palette.Surface,
		BorderWidth: 1, BorderColor: s.Palette.Border, Justify: s.Center, Align: s.Center}
	dropOver = dropZone.With(ui.Style{BorderWidth: 2, BorderColor: s.Palette.Accent})
)

func (g *gallery) overview() {
	ui.Text("Everything here is laid out and drawn by MyGo itself: no HTML, no JavaScript, no cgo. " +
		"The view runs once; what changes is bound to signals, and only what they affect is laid out and painted again.").Style(muted)
	ui.Row().Style(wrapRow).Children(func() {
		card("Counter", func() {
			count := ui.NewSignal(0)
			ui.Textf("%d", count).Style(counterText).ContentTransition(ui.ContentTransition{Numeric: true})
			ui.Row().Style(row).Children(func() {
				ui.Button("−").Label("Decrement").Style(square).OnClick(func() { count.Update(dec) })
				ui.PrimaryButton("Increment").OnClick(func() { count.Update(inc) })
			})
		})
		card("Live data", func() {
			ui.Text("A goroutine pushes a sample every second with Window.Update.").Style(note)
			g.sparkline()
		})
		card("Files", func() {
			files := ui.NewSignalFunc[[]string](nil, nil)
			over := ui.NewSignal(false)
			ui.Column().Style(func() ui.Style {
				if over.Get() {
					return dropOver
				}
				return dropZone
			}).Label("Drop zone").OnFileDragOver(over.Set).OnFileDrop(files.Set).Children(func() {
				ui.Dynamic(func() {
					fs := files.Get()
					if len(fs) == 0 {
						ui.Text("Drop files here").Style(muted)
					}
					for i, f := range fs {
						if i == 3 {
							ui.Text(fmt.Sprintf("and %d more", len(fs)-i)).Style(small)
							break
						}
						ui.Text(filepath.Base(f)).Style(ui.Style{FontSize: 12, MaxLines: 1})
					}
				})
			})
		})
	})
}

// sparkline draws the live samples, painted again as they change.
func (g *gallery) sparkline() {
	el := ui.Box().Style(spark).Label("Samples").Draw(func(p *ui.Painter, r ui.Rect) {
		samples := g.samples.Peek()
		if len(samples) < 2 {
			return
		}
		var path ui.Path
		for i, v := range samples {
			x := r.X + 6 + float32(i)/float32(len(samples)-1)*(r.W-12)
			y := r.Y + r.H - 6 - float32(v)*(r.H-12)
			if i == 0 {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
		}
		p.StrokePath(&path, 2, p.Theme().Accent)
	})
	ui.Effect(func() {
		g.samples.Get()
		el.Repaint()
	})
}

var (
	modalButtons = ui.Style{Direction: s.Horizontal, Gap: 8, Justify: s.End}
	modalTitle   = ui.Style{FontSize: 18, FontWeight: s.Bold}
)

// modal is the dialog that Open dialog on the Overlays page and Enter in
// the Text page's email field open, over any page.
func (g *gallery) modal() {
	ui.Dialog(g.dialog, func(panel ui.Element) {
		ui.Text("A modal dialog").Style(modalTitle)
		ui.Text("Click outside or press Escape to close it.").Style(muted)
		ui.Row().Style(modalButtons).Children(func() {
			ui.PrimaryButton("Done").OnClick(func() { g.dialog.Set(false) })
		})
	})
}

// live pushes a sample every second, from a goroutine, as an app's data
// comes: the window draws nothing in between.
func (g *gallery) live() {
	x, sample := 0.0, func(x float64) float64 { return 0.5 + 0.35*math.Sin(x) + 0.1*math.Sin(x*3.1) }
	// A minute of samples to start with, then one a second, when the clock
	// changes.
	history := make([]float64, 60)
	for i := range history {
		x += 0.35
		history[i] = sample(x)
	}
	g.win.Update(func() { g.samples.Set(history) })
	for {
		time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)))
		x += 0.35
		v := sample(x)
		g.win.Update(func() {
			g.now.Set(time.Now())
			s := g.samples.Peek()
			g.samples.Set(append(s[1:len(s):len(s)], v))
		})
	}
}

func main() {
	g := newGallery("/overview")
	// The languages of the Languages page's menu.
	mygo.App.SetLanguages(galleryLanguages...)
	mygo.App.WhenReady(func() {
		g.win = mygo.NewWindow(mygo.WindowOptions{
			Title:    "MyGo UI Gallery",
			Width:    980,
			Height:   720,
			MinWidth: 640, MinHeight: 480,
			StateKey: "gallery",
			Content:  ui.View(g.view),
		})
		go g.live()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
