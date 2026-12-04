//go:build !js

package mygo

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/internal/update"
)

// A full update whose signed archive contains an app bundle older than or
// equal to the running version must be refused even when the manifest
// claims a higher version.
func TestInstallUpdateRefusesOlderBundle(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	contents := filepath.Join(src, "MyApp.app", "Contents")
	if err := os.MkdirAll(contents, 0o755); err != nil {
		t.Fatal(err)
	}
	plist := "<plist><dict>\n\t<key>CFBundleShortVersionString</key>\n\t<string>0.20.0</string>\n</dict></plist>"
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err := update.WriteArchive(&archive, src, []string{"MyApp.app"}); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archive.Bytes())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive.Bytes())
	}))
	defer srv.Close()

	m := update.Manifest{
		Version:   "0.25.0",
		URL:       srv.URL + "/app.tar.gz",
		Size:      int64(archive.Len()),
		Signature: update.Sign(priv, sum[:]),
	}
	target, _ := installedApp(t)
	err = installUpdate(t.Context(), httpGet, m, base64.StdEncoding.EncodeToString(pub), "0.24.4", target, nil)
	if err == nil {
		t.Fatal("installUpdate accepted a signed older bundle under a newer manifest version")
	}
}

// checkBundle refuses bundles older than or equal to current, accepts newer
// ones, and ignores directories without an .app bundle (other platforms).
func TestUpdateBundleMustBeNewer(t *testing.T) {
	bundle := func(v string) string {
		dir := t.TempDir()
		c := filepath.Join(dir, "MyApp.app", "Contents")
		if err := os.MkdirAll(c, 0o755); err != nil {
			t.Fatal(err)
		}
		plist := "<plist><dict>\n\t<key>CFBundleShortVersionString</key>\n\t<string>" + v + "</string>\n</dict></plist>"
		if err := os.WriteFile(filepath.Join(c, "Info.plist"), []byte(plist), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	if err := checkBundle(bundle("0.20.0"), "0.24.4"); err == nil {
		t.Fatal("an older bundle was accepted")
	}
	if err := checkBundle(bundle("0.24.4"), "0.24.4"); err == nil {
		t.Fatal("an equal version bundle was accepted")
	}
	if err := checkBundle(bundle("0.25.0"), "0.24.4"); err != nil {
		t.Fatal(err)
	}
	if err := checkBundle(t.TempDir(), "0.24.4"); err != nil {
		t.Fatalf("no bundle (another platform's update): %v", err)
	}
}
