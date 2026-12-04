package parser

import (
	"strings"
	"testing"
)

func TestAutolinkEmailSkipsFilePathsAndExtensions(t *testing.T) {
	noMailto := []string{
		"Screenshot 2026-11-25 at 8.20.35 PM@2x.png",
		"/tmp/icon@2x.png",
		"/tmp/a@b.com",
		`C:\dir\a@b.com`,
		"notes@v2.md",
		"archive@v1.tar.gz",
	}
	for _, in := range noMailto {
		got := Parse(in).HTML()
		if strings.Contains(got, "mailto:") {
			t.Errorf("Parse(%q) unexpectedly linked email: %s", in, got)
		}
	}

	wantMailto := []struct {
		in   string
		href string
	}{
		{"write to someone@example.com", `href="mailto:someone@example.com"`},
		{"see /tmp/icon@2x.png or contact dev@example.org", `href="mailto:dev@example.org"`},
		{"explicit mailto:PM@2x.png still links", `href="mailto:PM@2x.png"`},
	}
	for _, tc := range wantMailto {
		got := Parse(tc.in).HTML()
		if !strings.Contains(got, tc.href) {
			t.Errorf("Parse(%q) = %s, want %s", tc.in, got, tc.href)
		}
	}
}
