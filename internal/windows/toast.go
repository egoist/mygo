//go:build windows && (amd64 || arm64)

package windows

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/toastid"
)

// Only StartToasts links the implementation. The Backend's tray methods
// are reachable even in apps that never send a notification.
// Windows has one application per process, with one COM activator.
// Only the main thread reads or changes this registration.
var linkedToasts toastBackend

type toastBackend interface {
	deliverNotification(*platform.Notification) error
	removeToast(string)
	clearToasts()
	stopToasts()
}

type toastService struct {
	b         *Backend
	app       string
	cookie    uint32
	cache     string
	launchDir string
	protocol  bool
	swept     bool
}

// StartToasts connects notifications to an app on the main thread.
// Resolve its identifier only on first use, after the app has set its name.
func StartToasts(b *Backend, id func() string, protocol bool) {
	if linkedToasts != nil || b.exiting {
		return
	}
	app, class := toastid.Identity(id())
	t := &toastService{b: b, app: app, protocol: protocol}
	linkedToasts = t
	// Older shells require a Start menu shortcut carrying the activator.
	if windowsBuild() < 18362 || !has(winrt().activateInstance) || !has(winrt().getActivationFactory) {
		return
	}
	dir, err := os.UserCacheDir()
	if err != nil || !t.start(class) {
		return
	}
	t.cache = filepath.Join(dir, app, "ToastImages")
	t.launchDir = filepath.Join(dir, app, "ToastActions")
	t.pruneLaunches(false)
}

// Tag and Group have a limit of 16 characters on older versions. Keep
// original IDs out of protocol URLs, including on a cold start.
func toastKey(s string) string {
	hash := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(hash[:12])
}

func toastXML(n *platform.Notification, image string, urls []string) string {
	var buf strings.Builder
	// Keep encoding/xml's package initialization out of webview-only apps.
	escape := func(s string) {
		for _, r := range s {
			switch r {
			case '&', '<', '>', '"', '\'', '\n', '\r', '\t':
				fmt.Fprintf(&buf, "&#%d;", r)
			default:
				if r < 32 || r == 0xfffe || r == 0xffff {
					r = '�'
				}
				buf.WriteRune(r)
			}
		}
	}
	// Apps with only per-notification listeners can receive actions only
	// in the running instance. Windows can call their live COM class directly.
	launch := toastArguments(n.ID, "")
	kind := "foreground"
	if len(urls) > 0 {
		kind = "protocol"
		launch = urls[0]
	}
	fmt.Fprintf(&buf, `<toast activationType="%s" launch="%s"><visual><binding template="ToastGeneric">`, kind, launch)
	for _, s := range []string{n.Title, n.Subtitle, n.Body} {
		if s != "" {
			buf.WriteString("<text>")
			escape(s)
			buf.WriteString("</text>")
		}
	}
	if image != "" {
		buf.WriteString(`<image placement="appLogoOverride" src="`)
		escape(image)
		buf.WriteString(`"/>`)
	}
	buf.WriteString("</binding></visual>")
	if len(n.Actions) > 0 {
		buf.WriteString("<actions>")
		for i, a := range n.Actions {
			buf.WriteString(`<action content="`)
			escape(a.Title)
			kind, args := "background", toastArguments(n.ID, a.ID)
			if a.Foreground {
				kind = "foreground"
			}
			if len(urls) > 0 {
				kind, args = "protocol", urls[i+1]
			}
			fmt.Fprintf(&buf, `" activationType="%s" arguments="%s"/>`, kind, args)
		}
		buf.WriteString("</actions>")
	}
	if n.Silent || n.Level == platform.NotificationPassive {
		buf.WriteString(`<audio silent="true"/>`)
	}
	buf.WriteString("</toast>")
	return buf.String()
}

// The shell reads images asynchronously and can display them after exit.
// Keep a local file for the maximum desktop Toast lifetime.
func (t *toastService) image(data []byte) string {
	if t.cache == "" || len(data) == 0 {
		return ""
	}
	var ext string
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		ext = ".png"
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		ext = ".jpg"
	default:
		return ""
	}
	if os.MkdirAll(t.cache, 0700) != nil {
		return ""
	}
	if !t.swept {
		t.swept = true
		entries, _ := os.ReadDir(t.cache)
		cutoff := time.Now().Add(-7 * 24 * time.Hour)
		for _, e := range entries {
			if len(e.Name()) != 68 || (!strings.HasSuffix(e.Name(), ".jpg") && !strings.HasSuffix(e.Name(), ".png")) {
				continue
			}
			if info, err := e.Info(); err == nil && info.Mode().IsRegular() && info.ModTime().Before(cutoff) {
				os.Remove(filepath.Join(t.cache, e.Name()))
			}
		}
	}
	path := filepath.Join(t.cache, fmt.Sprintf("%x%s", sha256.Sum256(data), ext))
	if os.WriteFile(path, data, 0600) != nil {
		return ""
	}
	return (&url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(path)}).String()
}

const toastManager = "Windows.UI.Notifications.ToastNotificationManager"

// Vtable slots from windows.ui.notifications.h and windows.data.xml.dom.h.
// Each returned COM interface carries a reference for the caller.
func newToast(payload, tag, group string, passive bool) uintptr {
	doc := activate("Windows.Data.Xml.Dom.XmlDocument")
	defer release(doc)
	ioID := guid("6cd0e74e-ee65-4489-9ebf-ca43e87ba637")
	loader := queryInterface(doc, &ioID)
	defer release(loader)
	if loader == 0 || !toastSet(loader, 6, payload) { // LoadXml
		return 0
	}
	factoryID := guid("04124b20-82c6-4229-b109-fd9ed4662b53")
	factory := activationFactory("Windows.UI.Notifications.ToastNotification", &factoryID)
	defer release(factory)
	var toast uintptr
	if factory == 0 || failed(comCall(factory, 6, doc, uintptr(unsafe.Pointer(&toast)))) {
		return 0
	}
	props := toastProperties(toast)
	defer release(props)
	if props == 0 || !toastSet(props, 6, tag) || !toastSet(props, 8, group) || passive && failed(comCall(props, 10, 1)) {
		release(toast)
		return 0
	}
	return toast
}

func toastProperties(toast uintptr) uintptr {
	iid := guid("9dfb9fd1-143a-490e-90bf-b9fba7132de7")
	return queryInterface(toast, &iid)
}

func toastSet(obj uintptr, slot int, s string) bool {
	h := hstring(s)
	defer deleteHString(h)
	return h != 0 && !failed(comCall(obj, slot, h))
}

func (t *toastService) deliverNotification(n *platform.Notification) error {
	if t.showToast(n) {
		if old := t.b.notifications[n.ID]; old != nil {
			t.b.finishNotification(old.tray)
		}
		return nil
	}
	t.removeToast(n.ID)
	return t.b.showNotification(n)
}

func (t *toastService) showToast(n *platform.Notification) bool {
	if t.cookie == 0 {
		return false
	}
	tag, group := toastKey(n.ID), toastKey(n.Group)
	var urls []string
	if t.protocol {
		var err error
		urls, err = t.saveLaunches(n)
		if err != nil {
			return false
		}
	}
	toast := newToast(toastXML(n, t.image(n.Image), urls), tag, group, n.Level == platform.NotificationPassive)
	defer release(toast)
	managerID := guid("50ac103f-d235-4598-bbef-98fe4d1a3ad4")
	manager := activationFactory(toastManager, &managerID)
	defer release(manager)
	app := hstring(t.app)
	defer deleteHString(app)
	var notifier uintptr
	if toast == 0 || manager == 0 || app == 0 || failed(comCall(manager, 7, app, uintptr(unsafe.Pointer(&notifier)))) || notifier == 0 {
		return false
	}
	defer release(notifier)
	// Show replaces the same (Tag, Group). MyGo IDs also replace across groups.
	if failed(comCall(notifier, 6, toast)) {
		return false
	}
	t.removeOtherGroups(tag, group)
	return true
}

func toastHistory() uintptr {
	iid := guid("7ab93c52-0e48-4750-ba9d-1a4113981847")
	manager := activationFactory(toastManager, &iid)
	defer release(manager)
	var history uintptr
	if manager == 0 || failed(comCall(manager, 6, uintptr(unsafe.Pointer(&history)))) {
		return 0
	}
	return history
}

func (t *toastService) clearToasts() {
	t.pruneLaunches(true)
	if t.cookie != 0 {
		clearToastHistory(t.app)
	}
}

func clearToastHistory(id string) {
	history := toastHistory()
	if history == 0 {
		return
	}
	defer release(history)
	withHString(id, func(app uintptr) { comCall(history, 12, app) }) // ClearWithId
}

func (t *toastService) removeToast(id string) {
	tag := toastKey(id)
	if t.launchDir != "" {
		os.Remove(filepath.Join(t.launchDir, tag+".toast"))
	}
	t.removeOtherGroups(tag, "")
}

// Read the shell's snapshot, including notifications left by earlier runs.
// All our groups are nonempty, even for the default group.
func (t *toastService) removeOtherGroups(tag, keep string) {
	if t.cookie == 0 {
		return
	}
	history := toastHistory()
	if history == 0 {
		return
	}
	defer release(history)
	app := hstring(t.app)
	defer deleteHString(app)
	key := hstring(tag)
	defer deleteHString(key)
	for _, group := range toastGroups(history, app, tag) {
		if group != keep {
			withHString(group, func(g uintptr) { comCall(history, 8, key, g, app) }) // RemoveGroupedTagWithId
		}
	}
}

func toastList(history, app uintptr) uintptr {
	iid := guid("3bc3d253-2f31-4092-9129-8ad5abf067da")
	h2 := queryInterface(history, &iid)
	defer release(h2)
	var list uintptr
	if h2 == 0 || app == 0 || failed(comCall(h2, 7, app, uintptr(unsafe.Pointer(&list)))) || list == 0 {
		return 0
	}
	return list
}

func toastGroups(history, app uintptr, tag string) []string {
	list := toastList(history, app)
	if list == 0 {
		return nil
	}
	defer release(list)
	var groups []string
	var size uint32
	if failed(comCall(list, 7, uintptr(unsafe.Pointer(&size)))) {
		return nil
	}
	buffer := systemDLL("combase.dll").NewProc("WindowsGetStringRawBuffer")
	for i := range size {
		var toast uintptr
		if failed(comCall(list, 6, uintptr(i), uintptr(unsafe.Pointer(&toast)))) {
			continue
		}
		props := toastProperties(toast)
		release(toast)
		if props == 0 {
			continue
		}
		var key, group uintptr
		if !failed(comCall(props, 7, uintptr(unsafe.Pointer(&key)))) && !failed(comCall(props, 9, uintptr(unsafe.Pointer(&group)))) {
			k, _, _ := buffer.Call(key, 0)
			g, _, _ := buffer.Call(group, 0)
			if wstr(k) == tag {
				groups = append(groups, wstr(g))
			}
		}
		deleteHString(key)
		deleteHString(group)
		release(props)
	}
	return groups
}
