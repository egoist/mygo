//go:build (darwin || linux || windows) && !android

package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ffi"
)

// A module built with -trimpath has no Dir: the error says what to do about
// it, rather than that the module has no build for this system.
func TestTrimpathError(t *testing.T) {
	m := &Module{Name: "Trimmed"}
	l := ffi.New(m.Name, nil).From(m.Dir)
	err := m.checkFresh(l)
	if err == nil {
		t.Fatal("no error for a module that isn't there")
	}
	for _, want := range []string{"Trimmed", "-trimpath", "GOFLAGS=-trimpath=false", "MYGO_NATIVE_TRIMMED"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error doesn't mention %s: %v", want, err)
		}
	}

	// One that is found, as by its variable, needs no directory.
	file := filepath.Join(t.TempDir(), LibraryName(m.Name))
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(ffi.EnvVar(m.Name), file)
	if err := m.checkFresh(l); err != nil {
		t.Errorf("a library its variable names: %v", err)
	}
}
