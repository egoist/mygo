//go:build linux && !android && (amd64 || arm64 || loong64) && !android

package netproxy

import (
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/internal/wait"
)

// TestSystemLinux asks GIO, when it is installed, for the proxy of a URL:
// whatever the machine's settings, the answer is a proxy Go can use or
// none.
func TestSystemLinux(t *testing.T) {
	if gio.get(loadGIO) == nil {
		t.Log("no GIO: requests go direct")
	}
	p := system(&url.URL{Scheme: "https", Host: "example.com", Path: "/"})
	if p != nil && p.Host == "" {
		t.Errorf("system = %v, a proxy without a host", p)
	}
	t.Logf("system proxy: %v", p)
}

// TestLoadGIOWarmsDefaultsBeforeResolver verifies in a fresh process that
// loadGIO initializes GVfs and GNetworkMonitor before
// g_proxy_resolver_get_default runs. libproxy calls both while
// _g_io_module_get_default holds GIO's module lock, which deadlocks against a
// concurrent g_network_monitor_get_default (such as mygo.Network.Status) or
// g_vfs_get_default on another thread if they are not already initialized
// (#5244).
func TestLoadGIOWarmsDefaultsBeforeResolver(t *testing.T) {
	if os.Getenv("MYGO_TEST_LOAD_GIO_WARMS") != "1" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(wait.Context(t), exe, "-test.run=^TestLoadGIOWarmsDefaultsBeforeResolver$", "-test.v")
		env := make([]string, 0, len(os.Environ())+2)
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "XDG_CURRENT_DESKTOP=") {
				continue
			}
			env = append(env, kv)
		}
		cmd.Env = append(env, "MYGO_TEST_LOAD_GIO_WARMS=1", "XDG_CURRENT_DESKTOP=")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("subprocess failed: %v\n%s", err, out)
		}
		return
	}

	g := gio.get(loadGIO)
	if g == nil {
		t.Skip("no GIO installed")
	}

	lib, err := purego.Dlopen("libgio-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatalf("dlopen libgio: %v", err)
	}
	var typeFromName func(name string) uintptr
	var typeClassPeek func(typ uintptr) uintptr
	var typeIfacePeek func(typ uintptr) uintptr
	if !bind(lib, &typeFromName, "g_type_from_name") ||
		!bind(lib, &typeClassPeek, "g_type_class_peek") ||
		!bind(lib, &typeIfacePeek, "g_type_default_interface_peek") {
		t.Fatal("failed to bind GType inspection functions")
	}

	peekClass := func(name string) uintptr {
		typ := typeFromName(name)
		if typ == 0 {
			return 0
		}
		return typeClassPeek(typ)
	}
	peekIface := func(name string) uintptr {
		typ := typeFromName(name)
		if typ == 0 {
			return 0
		}
		return typeIfacePeek(typ)
	}

	if peekClass("GVfs") == 0 {
		t.Error("GVfs was not initialized by loadGIO before g_proxy_resolver_get_default")
	}
	if peekIface("GNetworkMonitor") == 0 {
		t.Error("GNetworkMonitor was not initialized by loadGIO before g_proxy_resolver_get_default")
	}
	if peekIface("GProxyResolver") != 0 {
		t.Error("GProxyResolver was already initialized before system called resolver")
	}

	_ = system(&url.URL{Scheme: "https", Host: "example.com", Path: "/"})
	if peekIface("GProxyResolver") == 0 {
		t.Error("GProxyResolver was not initialized after system lookup")
	}
}
