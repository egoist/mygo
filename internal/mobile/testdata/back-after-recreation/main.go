// Run on a dedicated Android test device with the check beside this file.
package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	mygo.App.OnDidBecomeActive(func() { log.Print("back-check: active") })
	mygo.App.WhenReady(func() {
		open := true
		mygo.NewWindow(mygo.WindowOptions{Content: ui.View(func(c *ui.Context) {
			ui.Text(c, "Behind the dialog")
			ui.Modal(c, &open, func() { ui.Text(c, "Dismiss with Back") })
			log.Printf("back-check: dialog %t", open)
		})})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
