// Package automationdiscovery is the directory of running desktop apps
// shared by plugins/automation and mygo-automation.
package automationdiscovery

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

// Identity names one launch, even after the system gives its PID out again.
type Identity struct {
	PID     int       `json:"pid"`
	Started time.Time `json:"started"`
}

// Instance is the record beside a listening socket.
type Instance struct {
	Identity
	Name       string `json:"name"`
	Executable string `json:"executable"`
	CWD        string `json:"cwd"`
}

// Base keeps the name short for Unix socket paths. A session remembers
// this launch's socket, so a reused PID cannot take over an old session.
// Never take a path to dial or remove from a record.
func (id Identity) Base() string {
	return strconv.Itoa(id.PID) + "-" + strconv.FormatInt(id.Started.UnixNano(), 36)
}

// Dir returns the private directory where desktop apps publish records.
// Only a publisher creates it. Readers get os.ErrNotExist if absent.
func Dir(create bool) (string, error) {
	var root string
	if runtime.GOOS == "linux" {
		root = os.Getenv("XDG_RUNTIME_DIR")
	}
	if root == "" {
		var err error
		root, err = os.UserCacheDir()
		if err != nil {
			return "", err
		}
	}
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("automation directory must be absolute: %q", root)
	}
	dir := filepath.Join(root, "mygo-automation")
	if create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() || !private(dir, fi) {
		return "", fmt.Errorf("automation directory %q must be private to the current user", dir)
	}
	return dir, nil
}
