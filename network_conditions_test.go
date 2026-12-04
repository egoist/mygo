//go:build !js

package mygo

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/ui"
)

func TestPageNetworkConditions(t *testing.T) {
	w, fw := testWindow(t, WindowOptions{})
	if err := w.Page().SetNetworkConditions(NetworkConditions{}); err != nil {
		t.Fatal(err)
	}
	if got := onMainValue(func() platform.NetworkConditions { return fw.Network }); got != (platform.NetworkConditions{}) {
		t.Errorf("default conditions = %+v", got)
	}
	conditions := NetworkConditions{
		Offline:            true,
		Latency:            1500 * time.Millisecond,
		DownloadThroughput: 4096,
		UploadThroughput:   1024,
	}
	if err := w.Page().SetNetworkConditions(conditions); err != nil {
		t.Fatal(err)
	}
	want := platform.NetworkConditions(conditions)
	if got := onMainValue(func() platform.NetworkConditions { return fw.Network }); got != want {
		t.Errorf("conditions = %+v, want %+v", got, want)
	}
	if err := w.Page().SetNetworkConditions(NetworkConditions{}); err != nil {
		t.Fatal(err)
	}
	if got := onMainValue(func() platform.NetworkConditions { return fw.Network }); got != (platform.NetworkConditions{}) {
		t.Errorf("conditions after reset = %+v", got)
	}
}

func TestPageNetworkConditionsValidation(t *testing.T) {
	w, fw := testWindow(t, WindowOptions{})
	want := platform.NetworkConditions{Offline: true}
	if err := w.Page().SetNetworkConditions(NetworkConditions{Offline: true}); err != nil {
		t.Fatal(err)
	}
	for _, conditions := range []NetworkConditions{
		{Latency: -time.Nanosecond},
		{DownloadThroughput: -1},
		{UploadThroughput: -1},
	} {
		if err := w.Page().SetNetworkConditions(conditions); err == nil {
			t.Errorf("SetNetworkConditions(%+v) succeeded", conditions)
		}
		if got := onMainValue(func() platform.NetworkConditions { return fw.Network }); got != want {
			t.Errorf("conditions after rejecting %+v = %+v, want %+v", conditions, got, want)
		}
	}
}

func TestPageNetworkConditionsErrors(t *testing.T) {
	w, fw := testWindow(t, WindowOptions{})
	failure := errors.New("network conditions failed")
	onMain(func() { fw.NetworkError = failure })
	defer onMain(func() { fw.NetworkError = nil })
	if err := w.Page().SetNetworkConditions(NetworkConditions{Offline: true}); !errors.Is(err, failure) {
		t.Errorf("SetNetworkConditions = %v, want %v", err, failure)
	}
	if got := onMainValue(func() platform.NetworkConditions { return fw.Network }); got != (platform.NetworkConditions{}) {
		t.Errorf("failed call changed conditions to %+v", got)
	}

	w.Destroy()
	if err := w.Page().SetNetworkConditions(NetworkConditions{}); !errors.Is(err, errDestroyed) {
		t.Errorf("SetNetworkConditions after Destroy = %v, want %v", err, errDestroyed)
	}
}

func TestPageNetworkConditionsNoPage(t *testing.T) {
	w := NewWindow(WindowOptions{Hidden: true, Content: ui.View(func(*ui.Context) {})})
	t.Cleanup(w.Destroy)
	if err := w.pg.SetNetworkConditions(NetworkConditions{}); !errors.Is(err, errNoPage) {
		t.Errorf("SetNetworkConditions of native UI = %v, want %v", err, errNoPage)
	}
}

func TestWebViewNetworkConditions(t *testing.T) {
	w, _, s := contentWindow(t, func(*ui.Context) {})
	first, err := w.NewWebView(WebViewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.NewWebView(WebViewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	views := s.WebViews()
	if len(views) != 2 {
		t.Fatalf("%d web views", len(views))
	}
	if err := first.Page().SetNetworkConditions(NetworkConditions{Offline: true}); err != nil {
		t.Fatal(err)
	}
	if err := second.Page().SetNetworkConditions(NetworkConditions{Latency: time.Second}); err != nil {
		t.Fatal(err)
	}
	if got := onMainValue(func() platform.NetworkConditions { return views[0].Network }); got != (platform.NetworkConditions{Offline: true}) {
		t.Errorf("first web view conditions = %+v", got)
	}
	if got := onMainValue(func() platform.NetworkConditions { return views[1].Network }); got != (platform.NetworkConditions{Latency: time.Second}) {
		t.Errorf("second web view conditions = %+v", got)
	}
}
