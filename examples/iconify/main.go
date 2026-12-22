// Iconify shows Iconify's icons in native UI, with the iconify plugin:
// icons bundled into the binary, which show at once and offline, and any
// other icon by name, downloaded as it shows.
//
//	go generate ./examples/iconify   # bundles the icons main.go names
//	go run ./examples/iconify
package main

//go:generate go run ../../plugins/iconify/cmd/iconify

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/iconify"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	page    = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Gap(18))
	title   = s.Of(s.FontSize(22), s.FontWeight(s.Bold))
	muted   = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	row     = s.Of(s.Gap(14), s.Align(s.Center), s.Wrap(true))
	large   = s.Of(s.Width(28), s.Height(28))
	preview = s.Of(s.Width(64), s.Height(64), s.TextColor(s.Palette.Accent))
)

// gallery is the window's view.
func gallery() {
	// draft is what the field holds, name the icon it shows.
	draft := ui.NewSignal("mdi:rocket-launch")
	name := ui.NewSignal(draft.Peek())
	ui.Column().Style(page).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			iconify.Icon("simple-icons:iconify").Style(large, s.TextColor(s.Palette.Accent))
			ui.Text("Iconify for MyGo").Style(title)
		})

		ui.Text("Bundled: in the binary, shown at once").Style(muted)
		ui.Row().Style(row).Children(func() {
			iconify.Icon("lucide:house").Style(large)
			iconify.Icon("mdi:github").Style(large)
			iconify.Icon("tabler:settings").Style(large)
			iconify.Icon("ph:rocket-launch-duotone").Style(large)
			iconify.Icon("material-symbols:favorite").Style(large, s.TextColor(s.Palette.Danger))
			iconify.Icon("solar:bell-bold").Style(large)
			iconify.Icon("carbon:cloud-upload").Style(large)
			iconify.Icon("heroicons:sparkles-solid").Style(large)
			// A set of many colors, in its own colors.
			ui.Image(iconify.SVG("logos:go")).Style(s.Height(28), s.Width(76))
		})

		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.PrimaryButton("").Label("Save").Children(func() {
				iconify.Icon("lucide:save")
				ui.Text("Save").Style(s.NoWrap(true))
			})
			ui.Button("").Label("Delete").Children(func() {
				iconify.Icon("lucide:trash-2")
				ui.Text("Delete").Style(s.NoWrap(true))
			})
		})

		ui.Text("Any icon by name, as you press Enter: downloaded, then kept on disk").Style(muted)
		ui.Row().Style(s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.TextInput(draft).Placeholder("prefix:name").OnSubmit(func() {
				name.Set(draft.Get())
			}).Label("Icon name").Style(s.Width(240))
			ui.DynamicOn(name.Get, func(n string) {
				iconify.Icon(n).Style(preview)
			})
		})
	})
}

func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:   "Iconify for MyGo",
			Width:   560,
			Height:  400,
			Content: ui.View(gallery),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
