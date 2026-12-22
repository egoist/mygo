// Package iconify shows Iconify's icons (https://iconify.design), more than
// 200,000 of them in 150 sets, in MyGo's native UI (https://mygo.run):
//
//	iconify.Icon("lucide:house")
//	iconify.Icon("mdi:account").Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Danger))
//
// Icon shows an icon in the color of the text, as ui.Icon does. An icon the
// app bundled shows at once. Any other is downloaded from Iconify's API the
// first time a view shows it, in one request per icon set for the icons a
// view shows together, and kept on disk, so the next run shows it offline.
//
// To bundle icons into the binary, run the iconify command in the package
// that shows them: it finds the names in calls of Icon and SVG and writes
// them, with a file that adds them as the program starts:
//
//	//go:generate go run github.com/egoist/mygo/plugins/iconify/cmd/iconify
package iconify

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// IconData is an icon as Iconify describes it: its SVG body, the box the
// body is drawn in, and how it is turned.
type IconData struct {
	// Body is the inside of the <svg> element.
	Body string `json:"body"`
	// Left, Top, Width and Height are the viewBox.
	Left   float64 `json:"left,omitempty"`
	Top    float64 `json:"top,omitempty"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	// Rotate turns the icon by quarter turns, clockwise.
	Rotate int `json:"rotate,omitempty"`
	// HFlip and VFlip mirror it horizontally and vertically.
	HFlip bool `json:"hFlip,omitempty"`
	VFlip bool `json:"vFlip,omitempty"`
}

// SVG returns the icon as an SVG document whose size is its viewBox's, with
// its rotation and flips applied, as Iconify's iconToSVG does.
func (d IconData) SVG() string {
	body := d.Body
	l, t, w, h := d.Left, d.Top, d.Width, d.Height
	rotate := d.Rotate
	var tr []string
	switch {
	case d.HFlip && d.VFlip:
		rotate += 2
	case d.HFlip:
		tr = append(tr, "translate("+num(w+l)+" "+num(0-t)+")", "scale(-1 1)")
		l, t = 0, 0
	case d.VFlip:
		tr = append(tr, "translate("+num(0-l)+" "+num(h+t)+")", "scale(1 -1)")
		l, t = 0, 0
	}
	rotate = ((rotate % 4) + 4) % 4
	switch rotate {
	case 1:
		c := num(h/2 + t)
		tr = append([]string{"rotate(90 " + c + " " + c + ")"}, tr...)
	case 2:
		tr = append([]string{"rotate(180 " + num(w/2+l) + " " + num(h/2+t) + ")"}, tr...)
	case 3:
		c := num(w/2 + l)
		tr = append([]string{"rotate(-90 " + c + " " + c + ")"}, tr...)
	}
	if rotate%2 == 1 {
		l, t = t, l
		w, h = h, w
	}
	if len(tr) > 0 {
		body = `<g transform="` + strings.Join(tr, " ") + `">` + body + `</g>`
	}
	return `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="` + num(w) + `" height="` + num(h) +
		`" viewBox="` + num(l) + " " + num(t) + " " + num(w) + " " + num(h) + `">` + body + `</svg>`
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// rawIcon is an icon or an alias as a collection has it, whose fields may
// be missing: they come from its parent, then from the collection.
type rawIcon struct {
	Body                     *string  `json:"body"`
	Parent                   string   `json:"parent"`
	Left, Top, Width, Height *float64 `json:",omitempty"`
	Rotate                   int      `json:"rotate"`
	HFlip                    bool     `json:"hFlip"`
	VFlip                    bool     `json:"vFlip"`
}

// collection is an IconifyJSON document: a set's icons, or some of them.
type collection struct {
	Prefix                   string             `json:"prefix"`
	Icons                    map[string]rawIcon `json:"icons"`
	Aliases                  map[string]rawIcon `json:"aliases"`
	Left, Top, Width, Height *float64
	NotFound                 []string `json:"not_found"`
}

// maxAliasDepth bounds a chain of aliases, as Iconify's does.
const maxAliasDepth = 24

// resolve returns the icon name names in c, following its aliases.
func (c *collection) resolve(name string) (IconData, bool) {
	// The props the chain set so far, the nearest alias winning.
	var body *string
	var box [4]*float64 // left, top, width, height
	rotate, hflip, vflip := 0, false, false
	for range maxAliasDepth {
		r, ok := c.Icons[name]
		if !ok {
			if r, ok = c.Aliases[name]; !ok {
				return IconData{}, false
			}
		}
		if body == nil {
			body = r.Body
		}
		for i, v := range [4]*float64{r.Left, r.Top, r.Width, r.Height} {
			if box[i] == nil {
				box[i] = v
			}
		}
		rotate += r.Rotate
		hflip = hflip != r.HFlip
		vflip = vflip != r.VFlip
		if r.Parent == "" {
			if body == nil {
				return IconData{}, false
			}
			def := [4]float64{0, 0, 16, 16}
			for i, v := range [4]*float64{c.Left, c.Top, c.Width, c.Height} {
				if box[i] == nil && v != nil {
					box[i] = v
				}
				if box[i] != nil {
					def[i] = *box[i]
				}
			}
			return IconData{Body: *body, Left: def[0], Top: def[1], Width: def[2], Height: def[3],
				Rotate: rotate % 4, HFlip: hflip, VFlip: vflip}, true
		}
		name = r.Parent
	}
	return IconData{}, false
}

// registry holds the icons the app added or downloaded, and the SVGs
// parsed of them.
var registry = struct {
	sync.RWMutex
	icons map[string]IconData
	svgs  map[string]*ui.SVG
}{icons: map[string]IconData{}, svgs: map[string]*ui.SVG{}}

// AddCollection adds the icons and aliases of an IconifyJSON document, as
// the files of @iconify/json and the answers of Iconify's API are, or of
// a JSON array of them, as the iconify command writes.
func AddCollection(data []byte) error {
	var cs []collection
	if t := bytes.TrimSpace(data); len(t) > 0 && t[0] == '[' {
		if err := json.Unmarshal(t, &cs); err != nil {
			return fmt.Errorf("iconify: %w", err)
		}
	} else {
		var c collection
		if err := json.Unmarshal(data, &c); err != nil {
			return fmt.Errorf("iconify: %w", err)
		}
		cs = []collection{c}
	}
	for _, c := range cs {
		if c.Prefix == "" {
			return errors.New("iconify: a collection has no prefix")
		}
		for _, names := range []map[string]rawIcon{c.Icons, c.Aliases} {
			for name := range names {
				if d, ok := c.resolve(name); ok {
					Add(c.Prefix+":"+name, d)
				}
			}
		}
	}
	return nil
}

// Add adds an icon under its full name, "prefix:name", replacing any.
func Add(name string, d IconData) {
	registry.Lock()
	defer registry.Unlock()
	registry.icons[name] = d
	delete(registry.svgs, name)
}

// Lookup returns the icon of a full name, "prefix:name", if the app added
// it, bundled it or downloaded it.
func Lookup(name string) (IconData, bool) {
	registry.RLock()
	defer registry.RUnlock()
	d, ok := registry.icons[name]
	return d, ok
}

// SVG returns the icon of a full name, "prefix:name", to show with
// ui.Icon, ui.Image or Painter.Icon: nil if it isn't there, or MyGo can't
// parse it. It parses an icon once. Use Load to download icons first, or
// Icon, which does.
func SVG(name string) *ui.SVG {
	registry.RLock()
	s, ok := registry.svgs[name]
	d, has := registry.icons[name]
	registry.RUnlock()
	if ok || !has {
		return s
	}
	s, _ = ui.ParseSVG([]byte(d.SVG()))
	registry.Lock()
	defer registry.Unlock()
	if cur, ok := registry.svgs[name]; ok {
		return cur // parsed meanwhile: one SVG per icon
	}
	if registry.icons[name] == d {
		registry.svgs[name] = s
	}
	return s
}

// split returns the prefix and the name of "prefix:name", each lowercase
// letters and digits in parts joined by hyphens, as Iconify's are.
func split(full string) (prefix, name string, ok bool) {
	prefix, name, ok = strings.Cut(full, ":")
	return prefix, name, ok && validName(prefix) && validName(name)
}

func validName(s string) bool {
	if s == "" || s[0] == '-' || s[len(s)-1] == '-' || strings.Contains(s, "--") {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}
