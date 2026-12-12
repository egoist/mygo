package mygo

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/update"
)

// A feed still serving a release of an earlier MyGo, signed without
// signature2, has nothing newer for the app: checking finds it up to
// date. Its newer releases need signature2.
func TestCheckUpdateLegacyManifest(t *testing.T) {
	src := &testSource{m: update.Manifest{Version: "0.2.9", URL: "https://example.com/a.tar.gz", Signature: "legacy"}}
	for _, current := range []string{"0.2.9", "0.2.10-beta.1", "0.2.10"} {
		if up, err := checkUpdate(t.Context(), src, "", current, false); up != nil || err != nil {
			t.Errorf("running %s: checkUpdate = %+v, %v; want up to date", current, up, err)
		}
	}
	if up, err := checkUpdate(t.Context(), src, "", "0.2.8", false); up != nil || err == nil || !strings.Contains(err.Error(), "signature2") {
		t.Errorf("running 0.2.8: checkUpdate = %+v, %v; want an error naming signature2", up, err)
	}
}
