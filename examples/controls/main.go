// The system's controls in native UI (plugins/controls): AppKit's on macOS,
// UIKit's on iOS and Material's on Android, next to what the window draws,
// and package ui's own elsewhere. A glass button floats over the list.
//
//	go run ./cmd/mygo dev examples/controls
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/controls"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func view() {
	on, locked := ui.NewSignal(true), ui.NewSignal(false)
	volume, look := ui.NewSignal(0.4), ui.NewSignal(0)
	due, items := ui.NewSignal(time.Now()), ui.NewSignal(20)

	row := func(label string, control func()) {
		ui.Row().Style(s.Gap(12), s.Align(s.Center), s.MinHeight(36)).Children(func() {
			ui.Text(label).Style(s.Width(80), s.NoShrink(true))
			control()
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Column().Style(s.Padding(20), s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Column().Style(s.Gap(8)).Children(func() {
				row("Wi-Fi", func() { controls.Switch(on, "On this device") })
				row("Volume", func() {
					controls.Slider(volume, 0, 1).Label("Volume").Style(s.Grow(1))
					ui.Text(func() string { return fmt.Sprintf("%.0f%%", volume.Get()*100) }).Style(s.Width(44))
				})
				row("View", func() { controls.Segmented(look, "List", "Grid").Label("View") })
				row("Due", func() { controls.DatePicker(due).Label("Due") })
			}).Disabled(locked)
			row("", func() {
				controls.Button(func() string {
					if locked.Get() {
						return "Unlock"
					}
					return "Lock"
				}, func() { locked.Set(!locked.Peek()) })
				controls.Button("Reset", func() {
					on.Set(true)
					volume.Set(0.4)
					look.Set(0)
					due.Set(time.Now())
				}, controls.ButtonOptions{Look: controls.Prominent})
			})
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Height(0)).Children(func() {
			ui.For(func() []int {
				list := make([]int, items.Get())
				for i := range list {
					list[i] = i
				}
				return list
			}, func(i int) int { return i }, func(n int) {
				ui.Row().Style(s.Height(44), s.NoShrink(true), s.Padding(0, 20), s.Align(s.Center),
					s.Background(s.RGB(uint8(90+n*37%160), uint8(120+n*53%130), uint8(150+n*29%100)))).Children(func() {
					ui.Text(fmt.Sprintf("Item %d, which the window draws", n+1))
				})
			})
		})
	})
	ui.Row().Style(s.Position(s.Absolute), s.Bottom(32), s.Right(24)).Children(func() {
		controls.Button("Add an item", func() { items.Update(func(n int) int { return n + 1 }) },
			controls.ButtonOptions{Look: controls.Glass, Symbol: "plus", Large: true})
	})
}

func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "Controls", Width: 420, Height: 640, Content: ui.View(view)})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
