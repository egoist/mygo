package host_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/host/internal/gen"
)

func TestGeneratedUpToDate(t *testing.T) {
	want, err := gen.Render("..")
	if err != nil {
		t.Fatal(err)
	}
	for rel, expected := range want {
		path := filepath.Join("..", rel)
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v (run `go generate ./host`)", rel, err)
		}
		if !bytes.Equal(got, expected) {
			t.Errorf("%s is out of date with internal/platform or internal/scene; run `go generate ./host`", rel)
		}
	}
}
