//go:build windows && (amd64 || arm64)

package windows

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

type networkConditionsJSON struct {
	Offline    bool    `json:"offline"`
	Latency    float64 `json:"latency"`
	Download   float64 `json:"downloadThroughput"`
	Upload     float64 `json:"uploadThroughput"`
	URLPattern string  `json:"urlPattern"`
}

func TestNetworkConditionsParams(t *testing.T) {
	for _, c := range []struct {
		conditions platform.NetworkConditions
		offline    bool
		latency    float64
		download   float64
		upload     float64
	}{
		{download: -1, upload: -1},
		{
			conditions: platform.NetworkConditions{
				Offline:            true,
				Latency:            1500 * time.Millisecond,
				DownloadThroughput: 4096,
				UploadThroughput:   1024,
			},
			offline:  true,
			latency:  1500,
			download: 4096,
			upload:   1024,
		},
		{
			conditions: platform.NetworkConditions{Latency: 500 * time.Microsecond},
			latency:    0.5,
			download:   -1,
			upload:     -1,
		},
	} {
		var got networkConditionsJSON
		if err := json.Unmarshal([]byte(networkConditionsParams(c.conditions)), &got); err != nil {
			t.Fatal(err)
		}
		if got.Offline != c.offline || got.Latency != c.latency || got.Download != c.download || got.Upload != c.upload {
			t.Errorf("parameters for %+v = %+v, want offline %v, latency %v, download %v, upload %v", c.conditions, got, c.offline, c.latency, c.download, c.upload)
		}
	}
}

func TestNetworkConditionsRuleParams(t *testing.T) {
	var empty struct {
		Matched []networkConditionsJSON `json:"matchedNetworkConditions"`
	}
	if err := json.Unmarshal([]byte(networkConditionsRuleParams(platform.NetworkConditions{})), &empty); err != nil {
		t.Fatal(err)
	}
	if len(empty.Matched) != 0 {
		t.Errorf("zero conditions have %d rules, want none", len(empty.Matched))
	}

	var got struct {
		Matched []networkConditionsJSON `json:"matchedNetworkConditions"`
	}
	conditions := platform.NetworkConditions{
		Offline:            true,
		Latency:            500 * time.Microsecond,
		DownloadThroughput: 4096,
		UploadThroughput:   1024,
	}
	if err := json.Unmarshal([]byte(networkConditionsRuleParams(conditions)), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Matched) != 1 {
		t.Fatalf("%d rules, want one", len(got.Matched))
	}
	rule := got.Matched[0]
	if rule.URLPattern != "" || !rule.Offline || rule.Latency != 0.5 || rule.Download != 4096 || rule.Upload != 1024 {
		t.Errorf("rule = %+v, want a global offline rule with the given latency and throughput", rule)
	}
}
