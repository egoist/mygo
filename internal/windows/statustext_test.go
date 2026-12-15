//go:build windows && (amd64 || arm64)

package windows

import (
	"net/http"
	"testing"
)

// TestStatusText matches http.StatusText for the codes answered here, and
// gives "" for a code http.StatusText does not know, as it does: the
// backend must not import net/http to get the texts (issue #3732).
func TestStatusText(t *testing.T) {
	for _, status := range []int{200, 204, 301, 302, 303, 307, 308, 400, 401, 403, 404, 405, 500, 501, 502, 503, 504, 999, 0, -1} {
		if got, want := statusText(status), http.StatusText(status); got != want {
			t.Errorf("statusText(%d) = %q, http.StatusText = %q", status, got, want)
		}
	}
}
