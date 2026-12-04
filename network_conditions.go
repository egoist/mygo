package mygo

import (
	"errors"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

// NetworkConditions configures Page.SetNetworkConditions. The zero value
// restores normal networking.
type NetworkConditions struct {
	// Offline makes the page's network requests fail as they would without
	// an internet connection.
	Offline bool
	// Latency is the minimum delay applied to network requests.
	Latency time.Duration
	// DownloadThroughput and UploadThroughput limit bytes per second; zero
	// means unlimited.
	DownloadThroughput int64
	UploadThroughput   int64
}

// SetNetworkConditions changes how the page's network behaves, including its
// navigations and subresources. The conditions affect only this page and stay
// in effect across navigations until replaced; NetworkConditions{} restores
// normal networking.
//
//	page.SetNetworkConditions(mygo.NetworkConditions{Offline: true})
//	defer page.SetNetworkConditions(mygo.NetworkConditions{})
//
// It is supported on Windows with WebView2. macOS, Linux, browsers and phones
// return errors.ErrUnsupported. It is safe from any goroutine and waits until
// the backend has applied the conditions.
func (p *Page) SetNetworkConditions(conditions NetworkConditions) error {
	if p.w.content {
		return errNoPage
	}
	if conditions.Latency < 0 {
		return errors.New("mygo: network latency must not be negative")
	}
	if conditions.DownloadThroughput < 0 {
		return errors.New("mygo: download throughput must not be negative")
	}
	if conditions.UploadThroughput < 0 {
		return errors.New("mygo: upload throughput must not be negative")
	}
	ch := make(chan error, 1)
	p.w.do(func(n platform.Window) {
		n.SetNetworkConditions(platform.NetworkConditions(conditions), func(err error) { deliver(ch, err) })
	})
	if p.w.IsDestroyed() {
		return errDestroyed
	}
	return await(ch)
}
