package iconify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/internal/wait"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// reset empties the registry and points the loader at hosts, keeping icons
// in dir.
func reset(t *testing.T, dir string, hosts ...string) {
	t.Helper()
	registry.Lock()
	registry.icons, registry.svgs = map[string]IconData{}, map[string]*ui.SVG{}
	registry.Unlock()
	SetAPI(hosts...)
	SetCacheDir(dir)
}

// The nearest alias's box wins, rotations add and flips cancel, along the
// chain, and the collection's size fills in what no icon set.
func TestAliases(t *testing.T) {
	reset(t, "")
	err := AddCollection([]byte(`{
		"prefix": "x", "height": 32,
		"icons": {"base": {"body": "<path d='M0 0h1'/>", "width": 20, "rotate": 1, "hFlip": true}},
		"aliases": {
			"a": {"parent": "base", "rotate": 2, "hFlip": true, "width": 40},
			"b": {"parent": "a", "rotate": 3, "vFlip": true},
			"loop": {"parent": "loop"},
			"orphan": {"parent": "none"}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]IconData{
		"x:base": {Body: "<path d='M0 0h1'/>", Width: 20, Height: 32, Rotate: 1, HFlip: true},
		"x:a":    {Body: "<path d='M0 0h1'/>", Width: 40, Height: 32, Rotate: 3},
		"x:b":    {Body: "<path d='M0 0h1'/>", Width: 40, Height: 32, Rotate: 2, VFlip: true},
	}
	for name, w := range want {
		if got, ok := Lookup(name); !ok || got != w {
			t.Errorf("%s = %+v, %v; want %+v", name, got, ok, w)
		}
	}
	for _, name := range []string{"x:loop", "x:orphan"} {
		if _, ok := Lookup(name); ok {
			t.Errorf("%s added", name)
		}
	}
}

// What Iconify's iconToSVG makes of the same icons.
func TestSVG(t *testing.T) {
	cases := []struct {
		d    IconData
		want string
	}{
		{IconData{Body: "B", Left: 1, Top: 2, Width: 10, Height: 20},
			`width="10" height="20" viewBox="1 2 10 20">B</svg>`},
		{IconData{Body: "B", Left: 1, Top: 2, Width: 10, Height: 20, HFlip: true},
			`width="10" height="20" viewBox="0 0 10 20"><g transform="translate(11 -2) scale(-1 1)">B</g></svg>`},
		{IconData{Body: "B", Width: 24, Height: 24, VFlip: true},
			`viewBox="0 0 24 24"><g transform="translate(0 24) scale(1 -1)">B</g></svg>`},
		{IconData{Body: "B", Width: 10, Height: 20, Rotate: 1},
			`width="20" height="10" viewBox="0 0 20 10"><g transform="rotate(90 10 10)">B</g></svg>`},
		{IconData{Body: "B", Width: 10, Height: 20, Rotate: 3},
			`width="20" height="10" viewBox="0 0 20 10"><g transform="rotate(-90 5 5)">B</g></svg>`},
		{IconData{Body: "B", Width: 10, Height: 20, HFlip: true, VFlip: true},
			`width="10" height="20" viewBox="0 0 10 20"><g transform="rotate(180 5 10)">B</g></svg>`},
		{IconData{Body: "B", Width: 24, Height: 24, Rotate: 1, HFlip: true},
			`<g transform="rotate(90 12 12) translate(24 0) scale(-1 1)">B</g></svg>`},
	}
	for _, c := range cases {
		if got := c.d.SVG(); !strings.HasSuffix(got, c.want) {
			t.Errorf("%+v:\n got %s\nwant …%s", c.d, got, c.want)
		}
	}
	s, err := ui.ParseSVG([]byte(cases[3].d.SVG()))
	if err != nil {
		t.Fatal(err)
	}
	if w, h := s.Size(); w != 20 || h != 10 {
		t.Errorf("parsed size %v×%v, want 20×10", w, h)
	}
}

// api serves the sets it has, as Iconify's API does, counting requests.
func api(t *testing.T, sets map[string]string) (*httptest.Server, *atomic.Int32) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		body, ok := sets[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".json")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		// Only what was asked, and not_found for the rest.
		w.Write([]byte(strings.ReplaceAll(body, "ASKED", r.URL.Query().Get("icons"))))
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

const lucide = `{"prefix":"lucide","width":24,"height":24,
	"icons":{"house":{"body":"<path d='M3 10l9-7 9 7v11H3z' fill='currentColor'/>"}},
	"aliases":{"home":{"parent":"house"}},"not_found":["nope"],"asked":"ASKED"}`

// Icons asked together come in one request a set, through the hosts in
// turn, and stay on disk for a run without the network.
func TestLoad(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	t.Cleanup(down.Close)
	srv, requests := api(t, map[string]string{"lucide": lucide})
	dir := t.TempDir()
	reset(t, dir, down.URL, srv.URL)

	err := Load(context.Background(), "lucide:house", "lucide:home", "lucide:nope", "nosuch:icon", "Bad Name")
	if err == nil {
		t.Fatal("no error for missing icons")
	}
	for _, s := range []string{"no icon lucide:nope", "no such icon set", `"Bad Name" is no icon name`} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q doesn't say %q", err, s)
		}
	}
	if n := requests.Load(); n != 2 {
		t.Errorf("%d requests, want one for lucide and one for nosuch", n)
	}
	for _, name := range []string{"lucide:house", "lucide:home"} {
		if SVG(name) == nil {
			t.Errorf("%s not there", name)
		}
	}

	// Another run, offline: from disk.
	srv.Close()
	reset(t, dir, srv.URL)
	if err := Load(context.Background(), "lucide:home"); err != nil {
		t.Fatal(err)
	}
	if d, _ := Lookup("lucide:home"); !strings.Contains(d.Body, "M3 10l9-7") {
		t.Errorf("lucide:home from disk is %+v", d)
	}
}

// Icon shows a bundled icon at once, and one it downloads once it came.
func TestIcon(t *testing.T) {
	srv, _ := api(t, map[string]string{"lucide": lucide})
	reset(t, "", srv.URL)
	if err := AddCollection([]byte(`[{"prefix":"b","icons":{"square":{"body":"<rect width='16' height='16' fill='currentColor'/>"}}}]`)); err != nil {
		t.Fatal(err)
	}
	big := s.Of(s.Width(40), s.Height(40), s.TextColor(s.RGB(0, 0, 0)))
	tt := ui.NewTester(func() {
		ui.Row().Style(s.Background(s.RGB(255, 255, 255))).Children(func() {
			Icon("b:square").Style(big)
			Icon("lucide:house").Style(big)
		})
	}, 80, 40)
	// dark counts the dark pixels of the icon at i.
	dark := func(i int) int {
		img, n := tt.Image(), 0
		w := img.Rect.Dx() / 2
		for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
			for x := i * w; x < (i+1)*w; x++ {
				if c := img.RGBAAt(img.Rect.Min.X+x, y); c.R < 128 && c.A > 128 {
					n++
				}
			}
		}
		return n
	}
	if dark(0) == 0 {
		t.Error("the bundled icon doesn't show at once")
	}
	if dark(1) != 0 {
		t.Error("the icon downloading shows something")
	}
	wait.Until(t, "the downloaded icon to show", func() bool {
		tt.Frame()
		return dark(1) > 0
	})
}
