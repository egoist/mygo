package main

import (
	"crypto/rand"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/internal/toastid"
	"golang.org/x/sys/windows/registry"
)

func TestNSISToastOwnership(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles a cleanup script")
	}
	tool, err := nsisCompiler()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	c := &Config{Identifier: "toast." + rand.Text()}
	const exe = "Toast $ test.exe"
	app, class := toastid.Identity(c.Identifier)
	key := `Software\Classes\AppUserModelId\` + app
	scheme := `Software\Classes\` + app
	command := scheme + `\shell\open\command`
	defer registry.DeleteKey(registry.CURRENT_USER, key)
	for _, k := range []string{scheme, scheme + `\shell`, scheme + `\shell\open`, command} {
		defer registry.DeleteKey(registry.CURRENT_USER, k)
	}
	script := `Unicode true
RequestExecutionLevel user
OutFile "cleanup.exe"
Section
 StrCpy $INSTDIR $EXEDIR
  Push "marker"
  StrCpy $0 "zero"
  StrCpy $1 "one"
  SetErrors
` + nsisUnregisterToasts(c, exe) + `  IfErrors 0 stateLost
  StrCmp "$0/$1" "zero/one" 0 stateLost
  Pop $0
  StrCmp $0 "marker" stateOK
stateLost:
  SetErrorLevel 41
stateOK:
SectionEnd
`
	if err := writeNSIS(filepath.Join(dir, "test.nsi"), script); err != nil {
		t.Fatal(err)
	}
	runNSIS(t, dir, exec.Command(tool, "test.nsi"))
	clean := func() { runNSIS(t, dir, exec.Command(filepath.Join(dir, "cleanup.exe"), "/S")) }
	missing := func(path string) {
		k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
		if err == nil {
			k.Close()
		}
		if err != registry.ErrNotExist {
			t.Fatalf("%s: want absent, got %v", path, err)
		}
	}
	path := filepath.Join(dir, exe)
	cmd := `"` + path + `" -- mygo-toast "%1"`
	setNSISValue(t, key, "MyGoExecutable", path+".other")
	setNSISValue(t, key, "CustomActivator", "{"+class+"}")
	setNSISValue(t, command, "", cmd)
	clean()
	checkNSISValue(t, key, "MyGoExecutable", path+".other")
	checkNSISValue(t, command, "", cmd)
	setNSISValue(t, key, "MyGoExecutable", path)
	setNSISValue(t, command, "", "other")
	clean()
	checkNSISValue(t, command, "", "other")
	missing(key)
	setNSISValue(t, key, "MyGoExecutable", path)
	setNSISValue(t, key, "CustomActivator", "{"+class+"}")
	setNSISValue(t, command, "", cmd)
	clean()
	missing(key)
	missing(scheme)
	clean()
}

func runNSIS(t *testing.T, dir string, cmd *exec.Cmd) {
	t.Helper()
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", cmd.Path, err, out)
	}
}

func setNSISValue(t *testing.T, path, name, value string) {
	t.Helper()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if err := k.SetStringValue(name, value); err != nil {
		t.Fatal(err)
	}
}

func checkNSISValue(t *testing.T, path, name, want string) {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(path, err)
	}
	defer k.Close()
	if got, _, err := k.GetStringValue(name); err != nil || got != want {
		t.Errorf("%s %s = %q, %v, want %q", path, name, got, err, want)
	}
}
