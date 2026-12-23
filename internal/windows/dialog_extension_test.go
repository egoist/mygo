//go:build windows && (amd64 || arm64)

package windows

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func TestSaveDialogDefaultExtension(t *testing.T) {
	for _, tc := range []struct {
		name    string
		filters []platform.FileFilter
		want    string
	}{
		{name: "no filters"},
		{name: "extension", filters: []platform.FileFilter{{Extensions: []string{".txt", ".md"}}}, want: "txt"},
		{name: "skip empty filter", filters: []platform.FileFilter{{}, {Extensions: []string{"*.png"}}}, want: "png"},
		{name: "initial filter is all files", filters: []platform.FileFilter{{Extensions: []string{"*"}}, {Extensions: []string{"txt"}}}},
		{name: "mixed all files", filters: []platform.FileFilter{{Extensions: []string{"txt", "*.*"}}}},
		{name: "pattern before extension", filters: []platform.FileFilter{{Extensions: []string{"jp*g", "png"}}}, want: "png"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, ext := fileDialogFilters(tc.filters)
			if ext != tc.want {
				t.Errorf("default extension = %q, want %q", ext, tc.want)
			}
		})
	}
}
