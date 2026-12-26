package compat

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

var saved = ui.Box() // want[ERROR] 'ui.Box made in package initialization'

type compatApp struct {
	readOnly bool
	count    int
}

func view() {
	_ = saved
	n := ui.NewSignal(0)
	ui.Text(func() string { return fmt.Sprintf("%d", n.Get()) }) // want[PERF04] 'ui.Textf'

	// Regression: mutating app.count or taking &flag must not cause
	// checkEarlyReturn to emit a false semantic error on read-only fields/vars.
	app := &compatApp{readOnly: true}
	flag := true
	_ = &flag
	ui.Button("+").OnClick(func() { app.count++ })
	ui.Effect(func() {
		if app.readOnly {
			return
		}
		_ = n.Get()
	})
	ui.Effect(func() {
		if flag {
			return
		}
		_ = n.Get()
	})
}

func main() { ui.View(view) }
