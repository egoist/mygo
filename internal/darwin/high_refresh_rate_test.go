//go:build darwin && !ios

package darwin

import "testing"

// TestSetHighRefreshRate checks that setHighRefreshRate disables WebKit's
// PreferPageRenderingUpdatesNear60FPSEnabled feature on WKPreferences, and
// restores WebKit's default on a copy for window.open() children without
// mutating the opener's preferences. Under mygo_appstore, it is a no-op.
func TestSetHighRefreshRate(t *testing.T) {
	if !webViewBuilt {
		t.Skip("built with mygo_nowebview")
	}
	load()
	openWebKit()
	withPool(func() {
		cfg := alloc("WKWebViewConfiguration")
		defer release(cfg)
		prefs := send(cfg, "preferences")

		f, getSel, _ := findWebKitFeature(prefs, spiPreferPageRenderingUpdatesNear60FPSEnabled)
		if appStore {
			if f != 0 {
				t.Fatal("mygo_appstore build exposed private WebKit feature")
			}
			gotPrefs, gotShared := setHighRefreshRate(cfg, prefs, true, true)
			if gotPrefs != prefs || !gotShared {
				t.Errorf("mygo_appstore setHighRefreshRate mutated prefs/shared: %v, %v", gotPrefs != prefs, gotShared)
			}
			return
		}
		if f == 0 {
			t.Skip("WebKit does not expose PreferPageRenderingUpdatesNear60FPSEnabled")
		}
		if !sendBool(prefs, getSel, uintptr(f)) {
			t.Skip("WebKit default for PreferPageRenderingUpdatesNear60FPSEnabled is already false")
		}

		// Opt in on opener.
		prefs, shared := setHighRefreshRate(cfg, prefs, true, false)
		if shared {
			t.Error("shared became true")
		}
		if sendBool(prefs, getSel, uintptr(f)) {
			t.Error("setHighRefreshRate(true) did not disable PreferPageRenderingUpdatesNear60FPSEnabled")
		}

		// Simulate window.open(): child configuration shares opener's prefs.
		childCfg := alloc("WKWebViewConfiguration")
		defer release(childCfg)
		send(childCfg, "setPreferences:", uintptr(prefs))

		// Child with HighRefreshRate=false gets WebKit's default back on a copy;
		// opener keeps HighRefreshRate=true.
		childPrefs, childShared := setHighRefreshRate(childCfg, prefs, false, true)
		if childShared {
			t.Error("shared child prefs were not copied before restoring default")
		}
		if childPrefs == prefs {
			t.Error("child prefs pointer stayed identical to opener's")
		}
		if !sendBool(childPrefs, getSel, uintptr(f)) {
			t.Error("child with HighRefreshRate=false did not restore PreferPageRenderingUpdatesNear60FPSEnabled")
		}
		if sendBool(prefs, getSel, uintptr(f)) {
			t.Error("restoring child's default mutated opener's PreferPageRenderingUpdatesNear60FPSEnabled")
		}
	})
}
