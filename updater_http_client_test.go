//go:build !js

package mygo

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type updateTestTransport struct{ base http.RoundTripper }

func (t updateTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Update-Test", "custom")
	return t.base.RoundTrip(r)
}

func TestUpdaterHTTPClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/unsafe":
			http.Redirect(w, r, "http://example.invalid/file", http.StatusFound)
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		default:
			_, _ = io.WriteString(w, r.Header.Get("X-Update-Test"))
		}
	}))
	defer srv.Close()
	redirects := 0
	client := &http.Client{Transport: updateTestTransport{http.DefaultTransport}, CheckRedirect: func(*http.Request, []*http.Request) error { redirects++; return nil }}
	Updater.SetHTTPClient(client)
	// Changing the original client's fields does not change the stored copy.
	client.Transport = http.DefaultTransport
	t.Cleanup(func() { Updater.SetHTTPClient(nil) })
	body, err := httpGet(context.Background(), srv.URL+"/redirect")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(body)
	body.Close()
	if err != nil || string(got) != "custom" || redirects != 1 {
		t.Fatalf("response %q, err %v, redirects %d", got, err, redirects)
	}
	if _, err := httpGet(context.Background(), srv.URL+"/unsafe"); !errors.Is(err, errRedirect) {
		t.Fatalf("unsafe redirect: %v", err)
	}
	if redirects != 1 {
		t.Errorf("custom callback saw unsafe redirect: %d", redirects)
	}
	// A callback must not turn an allowed redirect into an insecure one.
	mutating := &http.Client{CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		req.URL.Host = "example.invalid"
		return nil
	}}
	Updater.SetHTTPClient(mutating)
	if _, err := httpGet(context.Background(), srv.URL+"/redirect"); !errors.Is(err, errRedirect) {
		t.Fatalf("redirect changed by callback: %v", err)
	}
	Updater.SetHTTPClient(nil)
	body, err = httpGet(context.Background(), srv.URL+"/ok")
	if err != nil {
		t.Fatal(err)
	}
	got, err = io.ReadAll(body)
	body.Close()
	if err != nil || strings.TrimSpace(string(got)) != "" {
		t.Fatalf("default response %q, err %v", got, err)
	}
}
