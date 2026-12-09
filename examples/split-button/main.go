// Split-button is a split button whose arrow opens a menu the app builds
// from elements: its own panel, rows, check marks, radio marks and
// submenu indicator.
//
//	go run ./examples/split-button
package main

import (
	"log"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	page = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Padding(32), s.Gap(16),
		s.Align(s.Start), s.Background(s.Palette.Background),
	)
	title = s.Of(s.FontSize(24), s.FontWeight(s.Bold))
	muted = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	panel = s.Of(
		s.Padding(6), s.Radius(12), s.MinWidth(240),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.18)}),
	)
	row = s.Of(
		s.Gap(10), s.Padding(8, 10), s.Radius(6),
		s.Focused(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)),
	)
	mark     = s.Of(s.Width(14), s.NoShrink(true), s.TextAlign(s.Center), s.TextColor(s.Palette.TextMuted))
	trailing = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
)

func view() {
	status := ui.NewSignal("Nothing chosen yet")
	autoSave := ui.NewSignal(true)
	format := ui.NewSignal("PDF")

	ui.Column().Style(page).Children(func() {
		ui.Text("Split button").Style(title)
		ui.Text("Open the arrow: the panel and every row below are built by the app from ui.Element.").Style(muted)

		save := ui.SplitButton("Save")
		save.Button.OnClick(func() { status.Set("Saved the document") })

		menu := save.Arrow.MenuBase(ui.NewSignal(false))
		menu.Popup(func(panelEl ui.Element) {
			panelEl.Style(panel)
			blank := func() string { return "" }
			item := func(el ui.Element, label string, markText func() string) ui.Element {
				return el.Style(row).Children(func() {
					ui.Text(markText).Style(mark)
					ui.Text(label).Style(s.Grow(1), s.NoWrap(true))
				})
			}

			item(menu.Item(), "Save as…", blank).
				OnClick(func() { status.Set("Chose Save as…") })
			item(menu.Item(), "Save a copy", blank).
				OnClick(func() { status.Set("Chose Save a copy") })

			menu.Separator().Style(s.Height(1), s.Margin(4, 8), s.Background(s.Palette.Border))

			item(menu.CheckItem(autoSave), "Auto save", func() string {
				if autoSave.Get() {
					return "✓"
				}
				return ""
			}).OnClick(func() {
				if autoSave.Peek() {
					status.Set("Auto save is on")
				} else {
					status.Set("Auto save is off")
				}
			})

			export := menu.Submenu()
			export.Trigger.Style(row).Children(func() {
				ui.Text("").Style(mark)
				ui.Text("Export").Style(s.Grow(1))
				ui.Text("›").Style(trailing)
			})
			export.Popup(func(panelEl ui.Element) {
				panelEl.Style(panel)
				for _, name := range []string{"PDF", "PNG", "SVG"} {
					name := name
					item(export.RadioItem(format, name), "As "+name, func() string {
						if format.Get() == name {
							return "●"
						}
						return ""
					}).OnClick(func() { status.Set("Exported as " + name) })
				}
			})
		})

		ui.Text(status).Style(muted)
		ui.Text(func() string {
			if autoSave.Get() {
				return "Auto save: on"
			}
			return "Auto save: off"
		}).Style(muted)
		ui.Text("Click the arrow, or press Alt+Down on Save. Up, Down, Left, Right and Enter work too.").Style(muted)
	})
}

func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:   "Split button",
			Width:   560,
			Height:  360,
			Content: ui.View(view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
