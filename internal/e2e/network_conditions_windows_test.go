//go:build windows && (amd64 || arm64)

package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func networkPage(dataURL, version string) string {
	return fmt.Sprintf(`<!doctype html><title>network</title><script>
		window.documentVersion = %q;
		window.fetchData = async () => {
			try { return "online " + await (await fetch(%q, {cache: "no-store"})).text() }
			catch { return "offline" }
		};
	</script>`, version, dataURL)
}

func TestNetworkConditions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/data" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			fmt.Fprint(w, "data")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, networkPage("/data", "initial"))
	}))
	defer server.Close()

	window := newWindow(t, mygo.WindowOptions{Title: "Network conditions", Width: 400, Height: 300})
	if err := window.Page().LoadURL(server.URL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, window, `document.title === "network" && typeof window.fetchData === "function"`)

	var view *mygo.WebView
	host := newWindow(t, mygo.WindowOptions{Title: "Network web view", Width: 400, Height: 300, Content: ui.View(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			if view != nil {
				ui.WebView(c, view).Grow(1)
			}
		})
	})})
	webView, err := host.NewWebView(mygo.WebViewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	host.Update(func() { view = webView })
	if err := webView.Page().LoadURL(server.URL); err != nil {
		t.Fatal(err)
	}
	waitForPage(t, webView.Page(), `document.title === "network" && typeof window.fetchData === "function"`)

	fetchState := func(p *mygo.Page) string {
		t.Helper()
		state, _ := mygo.EvalAs[string](p, "fetchData()")
		return state
	}
	check := func(name string, p *mygo.Page, want string) {
		t.Helper()
		eventually(t, name+" navigator", func() bool {
			online, _ := mygo.EvalAs[bool](p, "navigator.onLine")
			return online == (want != "offline")
		})
		eventually(t, name, func() bool { return fetchState(p) == want })
	}
	check("window before", window.Page(), "online data")
	check("web view before", webView.Page(), "online data")

	if err := window.Page().SetNetworkConditions(mygo.NetworkConditions{
		Latency:            time.Millisecond,
		DownloadThroughput: 1 << 20,
		UploadThroughput:   1 << 20,
	}); err != nil {
		t.Fatal(err)
	}
	check("window limited", window.Page(), "online data")
	if err := window.Page().SetNetworkConditions(mygo.NetworkConditions{Offline: true}); err != nil {
		t.Fatal(err)
	}
	check("window offline", window.Page(), "offline")
	check("web view while window is offline", webView.Page(), "online data")
	window.Page().LoadHTML(networkPage(server.URL+"/data", "window-after-offline"), "")
	waitFor(t, window, `window.documentVersion === "window-after-offline"`)
	check("window offline after navigation", window.Page(), "offline")
	if err := window.Page().SetNetworkConditions(mygo.NetworkConditions{}); err != nil {
		t.Fatal(err)
	}
	check("window restored", window.Page(), "online data")

	if err := webView.Page().SetNetworkConditions(mygo.NetworkConditions{Offline: true}); err != nil {
		t.Fatal(err)
	}
	check("web view offline", webView.Page(), "offline")
	check("window while web view is offline", window.Page(), "online data")
	webView.Page().LoadHTML(networkPage(server.URL+"/data", "webview-after-offline"), "")
	waitForPage(t, webView.Page(), `window.documentVersion === "webview-after-offline"`)
	check("web view offline after navigation", webView.Page(), "offline")
	if err := webView.Page().SetNetworkConditions(mygo.NetworkConditions{}); err != nil {
		t.Fatal(err)
	}
	check("web view restored", webView.Page(), "online data")
}

// Offline applies to requests that go through the network. The app's own
// pages and assets, served from a custom scheme, are answered by the app
// and keep loading, so a testing tool can drive its own frontend.
func TestNetworkConditionsCustomScheme(t *testing.T) {
	w := newWindow(t, mygo.WindowOptions{Title: "Network conditions custom scheme", Width: 300, Height: 200})
	if err := w.Page().LoadURL("app://localhost/"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, w, `window.run && document.readyState === "complete"`)
	fetch := func() string {
		t.Helper()
		got, err := mygo.EvalAs[string](w.Page(), `fetch("/echo", {method: "POST", body: "ping"}).then(r => r.text(), e => "failed: " + e)`)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := fetch(); got != "echo:ping" {
		t.Fatalf("the app's own page answered %q, want %q", got, "echo:ping")
	}
	if err := w.Page().SetNetworkConditions(mygo.NetworkConditions{Offline: true}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "navigator.onLine while offline", func() bool {
		online, _ := mygo.EvalAs[bool](w.Page(), "navigator.onLine")
		return !online
	})
	if got := fetch(); got != "echo:ping" {
		t.Errorf("offline page served from app:// got %q, want the app's own response", got)
	}
	if err := w.Page().SetNetworkConditions(mygo.NetworkConditions{}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "navigator.onLine after restoring", func() bool {
		online, _ := mygo.EvalAs[bool](w.Page(), "navigator.onLine")
		return online
	})
}
