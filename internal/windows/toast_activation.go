//go:build windows && (amd64 || arm64)

package windows

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/toastid"
)

func toastClassMissing(path string) bool {
	// Check the merged view so a per-user entry never shadows another handler.
	var key uintptr
	name := strings.TrimPrefix(path, `Software\Classes\`)
	r, _, _ := procRegOpenKeyExW.Call(hkeyClassesRoot, uintptr(unsafe.Pointer(u16(name))), 0, keyQueryValue, uintptr(unsafe.Pointer(&key)))
	if r == 0 {
		procRegCloseKey.Call(key)
	}
	return r == uintptr(syscall.ERROR_FILE_NOT_FOUND)
}

func registerToastApp(app, class, name, exe string, protocol bool) (err error) {
	key := `Software\Classes\AppUserModelId\` + app
	scheme := schemeKey(strings.ToLower(app))
	command := scheme + `\shell\open\command`
	open := func(path string) string { return `"` + path + `" -- mygo-toast "%1"` }
	fresh := toastClassMissing(key)
	owner, _ := regGet(hkeyCurrentUser, key, "MyGoExecutable")
	cmd, _ := regGet(hkeyCurrentUser, command, "")
	if !fresh {
		activator, _ := regGet(hkeyCurrentUser, key, "CustomActivator")
		// Earlier builds recorded only the activator and the protocol command.
		// Require both to match before adopting such a registration.
		if owner == "" && strings.EqualFold(cmd, open(exe)) {
			owner = exe
		}
		if owner == "" || activator != "{"+class+"}" {
			return fmt.Errorf("mygo: notification identity in use: %s", app)
		}
		if !strings.EqualFold(owner, exe) {
			if _, e := os.Stat(owner); !os.IsNotExist(e) {
				return fmt.Errorf("mygo: notification identity owned by %s", owner)
			}
		}
	}
	newScheme := protocol && toastClassMissing(scheme)
	ownedScheme := !fresh && strings.EqualFold(cmd, open(owner))
	if protocol && !newScheme && !ownedScheme {
		return fmt.Errorf("mygo: notification protocol in use: %s", app)
	}
	defer func() {
		if err != nil {
			if newScheme {
				regDeleteTree(hkeyCurrentUser, scheme)
			}
			if fresh {
				regDeleteTree(hkeyCurrentUser, key)
			}
		}
	}()
	if err = regSet(hkeyCurrentUser, key, "DisplayName", name); err != nil {
		return err
	}
	if err = regSet(hkeyCurrentUser, key, "CustomActivator", "{"+class+"}"); err != nil {
		return err
	}
	if protocol {
		if err = regSet(hkeyCurrentUser, scheme, "", "URL:"+name); err != nil {
			return err
		}
		if err = regSet(hkeyCurrentUser, scheme, "URL Protocol", ""); err != nil {
			return err
		}
		if err = regSet(hkeyCurrentUser, command, "", open(exe)); err != nil {
			return err
		}
	} else if ownedScheme {
		// This version no longer handles protocol launches.
		if err = regDeleteTree(hkeyCurrentUser, scheme); err != nil {
			return err
		}
	}
	return regSet(hkeyCurrentUser, key, "MyGoExecutable", exe)
}

func toastArguments(id, action string) string {
	encode := base64.RawURLEncoding.EncodeToString
	return "mygo." + encode([]byte(id)) + "." + encode([]byte(action))
}

func dispatchToast(h platform.AppHandler, args string) bool {
	s, ok := strings.CutPrefix(args, "mygo.")
	a, b, sep := strings.Cut(s, ".")
	if !ok || !sep || a == "" || strings.ContainsAny(s, "\r\n") {
		return false
	}
	decode := base64.RawURLEncoding.Strict().DecodeString
	id, err := decode(a)
	if err != nil {
		return false
	}
	action, err := decode(b)
	if err != nil {
		return false
	}
	if len(action) == 0 {
		h.NotificationClicked(string(id))
	} else {
		h.NotificationAction(string(id), string(action))
	}
	return true
}

// Protocol URLs can come from outside the shell. Put only random, single-use
// references in them. A replacement overwrites the previous set of references.
func (t *toastService) saveLaunches(n *platform.Notification) ([]string, error) {
	if err := os.MkdirAll(t.launchDir, 0700); err != nil {
		return nil, err
	}
	tag := toastKey(n.ID)
	var urls []string
	var data strings.Builder
	add := func(action string) {
		token := rand.Text()
		urls = append(urls, strings.ToLower(t.app)+":"+tag+"."+token)
		data.WriteString(token + " " + toastArguments(n.ID, action) + "\n")
	}
	add("")
	for _, a := range n.Actions {
		add(a.ID)
	}
	return urls, os.WriteFile(filepath.Join(t.launchDir, tag+".toast"), []byte(data.String()), 0600)
}

const toastLifetime = 7 * 24 * time.Hour

func (t *toastService) pruneLaunches(all bool) {
	if t.launchDir == "" {
		return
	}
	entries, _ := os.ReadDir(t.launchDir)
	cutoff := time.Now().Add(-toastLifetime)
	for _, e := range entries {
		if len(e.Name()) != 22 || !strings.HasSuffix(e.Name(), ".toast") {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && (all || info.ModTime().Before(cutoff)) {
			os.Remove(filepath.Join(t.launchDir, e.Name()))
		}
	}
}

func (t *toastService) takeLaunch(uri string) string {
	value, ok := strings.CutPrefix(uri, strings.ToLower(t.app)+":")
	tag, token, sep := strings.Cut(value, ".")
	if !ok || !sep || len(tag) != 16 || len(token) < 26 || strings.ContainsAny(tag, "\r\n") {
		return ""
	}
	if _, err := base64.RawURLEncoding.DecodeString(tag); err != nil {
		return ""
	}
	path := filepath.Join(t.launchDir, tag+".toast")
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || time.Since(info.ModTime()) > toastLifetime {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		key, args, ok := strings.Cut(line, " ")
		if ok && key == token && os.Remove(path) == nil {
			return args
		}
	}
	return ""
}

func (t *toastService) activate(uri string) {
	if args := t.takeLaunch(uri); args != "" {
		dispatchToast(t.b.h, args)
	}
}

func toastURI(args []string, app string) string {
	if len(args) == 3 && args[0] == "--" && args[1] == "mygo-toast" && strings.HasPrefix(args[2], strings.ToLower(app)+":") {
		return args[2]
	}
	return ""
}

// PrepareToastLaunch forwards to a live instance through the running object
// table, which never launches another executable. On cold start, consume the
// reference before startup code can clear or replace its notification, then
// deliver after Ready. A stale or forged reference opens no windows.
func PrepareToastLaunch(b *Backend, id string, args []string, second bool) (handled bool, deliver func()) {
	app, class := toastid.Identity(id)
	uri := toastURI(args, app)
	if uri == "" {
		return false, nil
	}
	if !second && forwardToast(app, class, uri) {
		return true, nil
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return true, nil
	}
	t := toastService{app: app, launchDir: filepath.Join(root, app, "ToastActions")}
	value := t.takeLaunch(uri)
	if value == "" {
		return true, nil
	}
	return false, func() { dispatchToast(b.h, value) }
}

func forwardToast(app, class, uri string) bool {
	clsid := guid(class)
	var obj uintptr
	hr, _, _ := oleaut32.NewProc("GetActiveObject").Call(uintptr(unsafe.Pointer(&clsid)), 0, uintptr(unsafe.Pointer(&obj)))
	if failed(hr) || obj == 0 {
		return false
	}
	defer release(obj)
	iid := guid("53e31837-6600-4a81-9395-75cffe746f94")
	cb := queryInterface(obj, &iid)
	if cb == 0 {
		return false
	}
	defer release(cb)
	return !failed(comCall(cb, 3, uintptr(unsafe.Pointer(u16(app))), uintptr(unsafe.Pointer(u16(uri))), 0, 0))
}

// INotificationActivationCallback is a process-lifetime singleton in the
// UI thread's STA. Protocol launches carry references, live-only toasts IDs.
type toastCOM struct {
	factory, activator *uintptr
	current            *toastService
}

var toastOnce sync.Once
var toastServer *toastCOM

func toastObjects() *toastCOM {
	toastOnce.Do(initToastCOM)
	return toastServer
}

func initToastCOM() {
	c := new(toastCOM)
	callbackID := guid("53e31837-6600-4a81-9395-75cffe746f94")
	factoryID := guid("00000001-0000-0000-c000-000000000046")
	query := func(this, riid, out uintptr) uintptr {
		p := (*uintptr)(native(out))
		*p = 0
		iid := *(*GUID)(native(riid))
		want := callbackID
		if this == uintptr(unsafe.Pointer(&c.factory)) {
			want = factoryID
		}
		if iid != iidIUnknown && iid != want {
			return 0x80004002
		}
		*p = this
		return 0
	}
	qi := syscall.NewCallback(query)
	ref := syscall.NewCallback(func(uintptr) uintptr { return 2 })
	unref := syscall.NewCallback(func(uintptr) uintptr { return 1 })
	activate := syscall.NewCallback(func(_, app, args, _, _ uintptr) uintptr {
		t := c.current
		if t == nil || app == 0 || args == 0 || wstr(app) != t.app {
			return 0x80070057
		}
		value := wstr(args)
		t.b.post(func() {
			if t.protocol {
				t.activate(value)
			} else {
				dispatchToast(t.b.h, value)
			}
		})
		return 0
	})
	create := syscall.NewCallback(func(_, outer, riid, out uintptr) uintptr {
		if outer != 0 {
			*(*uintptr)(native(out)) = 0
			return 0x80040110
		}
		return query(uintptr(unsafe.Pointer(&c.activator)), riid, out)
	})
	lock := syscall.NewCallback(func(uintptr, uintptr) uintptr { return 0 })
	c.factory = &[]uintptr{qi, ref, unref, create, lock}[0]
	c.activator = &[]uintptr{qi, ref, unref, activate}[0]
	toastServer = c
}

func (t *toastService) start(class string) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	c := toastObjects()
	clsid := guid(class)
	var hr uintptr
	if t.protocol {
		hr, _, _ = oleaut32.NewProc("RegisterActiveObject").Call(uintptr(unsafe.Pointer(&c.activator)), uintptr(unsafe.Pointer(&clsid)), 0, uintptr(unsafe.Pointer(&t.cookie)))
	} else {
		// CLSCTX_LOCAL_SERVER, REGCLS_MULTIPLEUSE. No LocalServer32 registration.
		hr, _, _ = ole32.NewProc("CoRegisterClassObject").Call(uintptr(unsafe.Pointer(&clsid)), uintptr(unsafe.Pointer(&c.factory)), 4, 1, uintptr(unsafe.Pointer(&t.cookie)))
	}
	if failed(hr) {
		return false
	}
	if registerToastApp(t.app, class, t.b.name, exe, t.protocol) != nil {
		t.stopToasts()
		return false
	}
	c.current = t
	return true
}

func (t *toastService) stopToasts() {
	if t.cookie != 0 {
		if t.protocol {
			oleaut32.NewProc("RevokeActiveObject").Call(uintptr(t.cookie), 0)
		} else {
			ole32.NewProc("CoRevokeClassObject").Call(uintptr(t.cookie))
		}
		toastObjects().current = nil
		t.cookie = 0
	}
}
