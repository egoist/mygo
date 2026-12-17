package ui

import (
	"testing"
	"time"
)

func TestTipNameRepro(t *testing.T) {
	tt := NewTester(func() {
		Button("Save").Tooltip("Save the file")
	}, 400, 300)
	tt.Hover("Save")
	tt.Advance(time.Second)
	for _, a := range tt.AccessAll() {
		if a.Role == RoleTooltip {
			t.Logf("role %d name %q description %q", a.Role, a.Name, a.Description)
			if a.Name != "Save the file" {
				t.Fatalf("name = %q, want %q", a.Name, "Save the file")
			}
		}
	}
}
