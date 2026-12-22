package iconify

import (
	"context"
	"log"
	"sync"

	"github.com/egoist/mygo/ui"
)

// Icon returns an element showing the icon of a full name, "prefix:name",
// as ui.Icon shows an SVG: in the color of the text, as high as the font
// size, unless its style sizes it.
//
//	iconify.Icon("lucide:house")
//
// An icon the app bundled or added shows at once. Any other is downloaded
// (Load) while its place stays empty, as wide as it is high. One that can't
// be shows nothing, and its error is logged once.
func Icon(name string) ui.Element {
	if s := SVG(name); s != nil {
		return ui.Icon(s)
	}
	c := ui.Current()
	icon := ui.NewSignal[*ui.SVG](nil)
	alive := true
	ui.OnCleanup(func() { alive = false })
	go func() {
		if err := Load(context.Background(), name); err != nil {
			if _, logged := failed.LoadOrStore(name, true); !logged {
				log.Print(err)
			}
			return
		}
		s := SVG(name)
		c.Post(func() {
			if alive {
				icon.Set(s)
			}
		})
	}()
	return ui.Icon(icon)
}

// failed are the names whose error Icon logged.
var failed sync.Map
