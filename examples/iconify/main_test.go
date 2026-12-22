package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/plugins/iconify"
	"github.com/egoist/mygo/ui"
)

// The bundled icons are there without the network, and the field's icon
// comes from the API as Enter is pressed.
func TestGallery(t *testing.T) {
	// An API that has every icon asked for, a circle.
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		icons := map[string]any{}
		for n := range strings.SplitSeq(r.URL.Query().Get("icons"), ",") {
			icons[n] = map[string]string{"body": "<circle cx='12' cy='12' r='9' fill='currentColor'/>"}
		}
		json.NewEncoder(w).Encode(map[string]any{
			"prefix": strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".json"),
			"width":  24, "height": 24, "icons": icons,
		})
	}))
	defer api.Close()
	iconify.SetAPI(api.URL)
	iconify.SetCacheDir("")

	for _, n := range []string{"simple-icons:iconify", "lucide:house", "mdi:github", "logos:go", "lucide:save", "lucide:trash-2"} {
		if iconify.SVG(n) == nil {
			t.Errorf("%s isn't bundled: run go generate ./examples/iconify", n)
		}
	}
	tt := ui.NewTester(gallery, 560, 400)
	wait.Until(t, "mdi:rocket-launch to come", func() bool {
		tt.Frame()
		return iconify.SVG("mdi:rocket-launch") != nil
	})
	if err := tt.Focus("Icon name"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("tabler:brand-golang")
	tt.Key(0, ui.KeyEnter)
	wait.Until(t, "tabler:brand-golang to come", func() bool {
		tt.Frame()
		return iconify.SVG("tabler:brand-golang") != nil
	})
}
