//go:build windows && (amd64 || arm64)

package windows

import (
	"crypto/rand"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/toastid"
	"github.com/egoist/mygo/internal/wait"
)

type toastEvents struct {
	platform.AppHandler
	events [][2]string
}

func (e *toastEvents) NotificationAction(id, action string) {
	e.events = append(e.events, [2]string{id, action})
}
func (e *toastEvents) NotificationClicked(id string) { e.events = append(e.events, [2]string{id, ""}) }

func TestToastPayload(t *testing.T) {
	n := &platform.Notification{ID: "mail/信件.?&", Title: "A < B", Subtitle: "fish & chips", Body: "\x01hello", Silent: true,
		Actions: []platform.NotificationAction{{ID: "read:标记", Title: `"read" & <hide>`}, {ID: "open", Title: "Open", Foreground: true}}}
	var content struct {
		Launch  string   `xml:"launch,attr"`
		Text    []string `xml:"visual>binding>text"`
		Actions []struct {
			Title      string `xml:"content,attr"`
			Args       string `xml:"arguments,attr"`
			Activation string `xml:"activationType,attr"`
		} `xml:"actions>action"`
		Audio struct {
			Silent bool `xml:"silent,attr"`
		} `xml:"audio"`
	}
	service := &toastService{app: "test", launchDir: t.TempDir()}
	urls, err := service.saveLaunches(n)
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal([]byte(toastXML(n, "file:///a&b.png", urls)), &content); err != nil {
		t.Fatal(err)
	}
	if !content.Audio.Silent || !slices.Equal(content.Text, []string{n.Title, n.Subtitle, "�hello"}) || len(content.Actions) != 2 {
		t.Fatalf("%+v", content)
	}
	e := new(toastEvents)
	service.b = &Backend{h: e}
	service.activate(content.Launch)
	service.activate(content.Launch)
	for i, a := range content.Actions {
		if a.Title != n.Actions[i].Title || a.Activation != "protocol" || a.Args != urls[i+1] {
			t.Fatalf("%+v", a)
		}
		fresh, err := service.saveLaunches(n)
		if err != nil {
			t.Fatal(err)
		}
		service.activate(a.Args)
		service.activate(fresh[i+1])
	}
	for _, bad := range []string{"", "other.YQ.", "mygo..", "mygo.YQ.**", "mygo.YQ..", "mygo.YQ.\n"} {
		if dispatchToast(e, bad) {
			t.Errorf("accepted %q", bad)
		}
	}
	if !slices.Equal(e.events, [][2]string{{n.ID, ""}, {n.ID, "read:标记"}, {n.ID, "open"}}) {
		t.Fatal(e.events)
	}
}

func TestToastLaunchReferences(t *testing.T) {
	s := &toastService{app: "test", launchDir: t.TempDir()}
	n := &platform.Notification{ID: "a", Actions: []platform.NotificationAction{{ID: "delete", Title: "Delete"}}}
	save := func() []string {
		u, err := s.saveLaunches(n)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	expired := save()
	past := time.Unix(1, 0)
	if err := os.Chtimes(filepath.Join(s.launchDir, toastKey(n.ID)+".toast"), past, past); err != nil {
		t.Fatal(err)
	}
	if s.takeLaunch(expired[0]) != "" {
		t.Fatal("expired launch")
	}
	old := save()
	current := save()
	for _, bad := range []string{old[0], old[1], "bad:" + current[1][5:], current[1] + "!", "test:../../not-a-path." + rand.Text()} {
		if s.takeLaunch(bad) != "" {
			t.Fatalf("accepted %q", bad)
		}
	}
	if s.takeLaunch(current[1]) != toastArguments("a", "delete") || s.takeLaunch(current[0]) != "" {
		t.Fatal("action did not consume the notification")
	}
	closed := save()
	s.removeToast("a")
	if s.takeLaunch(closed[0]) != "" {
		t.Fatal("accepted a closed notification")
	}
	cleared := save()
	s.clearToasts()
	if s.takeLaunch(cleared[1]) != "" {
		t.Fatal("accepted a cleared notification")
	}
}

// Use the real WinRT XML parser and read back the replacement keys and
// SuppressPopup without posting anything to the user's desktop.
func TestToastWinRT(t *testing.T) {
	if windowsBuild() < 18362 {
		t.Skip("legacy shell")
	}
	inMTA(t)
	loadShareRT()
	n := &platform.Notification{ID: strings.Repeat("mail", 64), Group: "会话", Title: "Only title", Level: platform.NotificationPassive}
	tag, group := toastKey(n.ID), toastKey(n.Group)
	payload := toastXML(n, "", []string{"test:launch"})
	if len(tag) != 16 || tag == group || !strings.Contains(payload, `silent="true"`) {
		t.Fatal(payload)
	}
	toast := newToast(payload, tag, group, true)
	if toast == 0 {
		t.Fatal("creating Windows Toast failed")
	}
	defer release(toast)
	props := toastProperties(toast)
	defer release(props)
	for slot, want := range map[int]string{7: tag, 9: group} {
		var h uintptr
		if failed(comCall(props, slot, uintptr(unsafe.Pointer(&h)))) {
			t.Fatal(slot)
		}
		got := readHString(h)
		deleteHString(h)
		if got != want {
			t.Fatalf("slot %d = %q want %q", slot, got, want)
		}
	}
	var passive byte
	if failed(comCall(props, 11, uintptr(unsafe.Pointer(&passive)))) || passive != 1 {
		t.Fatal("popup not suppressed")
	}
}

func TestToastImage(t *testing.T) {
	s := toastService{cache: filepath.Join(t.TempDir(), "a # b")}
	if got := s.image([]byte("invalid")); got != "" {
		t.Fatalf("invalid image: %s", got)
	}
	data := []byte("\x89PNG\r\n\x1a\n")
	uri := s.image(data)
	if !strings.HasPrefix(uri, "file:///") || !strings.Contains(uri, "a%20%23%20b/") || !strings.HasSuffix(uri, ".png") || uri != s.image(data) {
		t.Fatal(uri)
	}
}

func TestToastFallback(t *testing.T) {
	calls := stubNotifyIcon(t, nil)
	b := newNotificationTestBackend()
	defer func() { linkedToasts = nil }()
	linkedToasts = &toastService{b: b} // no registered activator
	b.trays[1] = &tray{b: b, h: &stubTrayHandler{}, id: 1, icon: 1, added: true}
	done := 0
	b.ShowNotification(&platform.Notification{ID: "fallback", Title: "Hi"}, func(err error) {
		done++
		if err != nil {
			t.Error(err)
		}
	})
	if done != 1 || len(*calls) == 0 || b.notifications["fallback"] == nil {
		t.Fatal("missing balloon")
	}
	b.RemoveAllNotifications()
	if len(b.notifications) != 0 {
		t.Fatal("balloon left behind")
	}
}

// TestToastHistory writes a temporary per-user registration and passive
// toasts. Run on a desktop with notifications enabled.
func TestToastHistory(t *testing.T) {
	if os.Getenv("MYGO_TEST_TOAST") != "1" {
		t.Skip("set MYGO_TEST_TOAST=1 on Windows 10 1903 or later")
	}
	inMTA(t)
	id := rand.Text()
	app, _ := toastid.Identity(id)
	defer regDeleteTree(hkeyCurrentUser, `Software\Classes\AppUserModelId\`+app)
	defer regDeleteTree(hkeyCurrentUser, schemeKey(strings.ToLower(app)))
	b := &Backend{name: "MyGo Toast Test"}
	StartToasts(b, func() string { return id }, true)
	defer func() { linkedToasts = nil }()
	service := linkedToasts.(*toastService)
	defer os.Remove(filepath.Dir(service.launchDir))
	defer os.Remove(service.launchDir)
	defer service.stopToasts()
	defer service.clearToasts()
	n := &platform.Notification{ID: "test", Title: "MyGo", Level: platform.NotificationPassive, Actions: []platform.NotificationAction{{ID: "test", Title: "Test"}}}
	check := func(want ...string) {
		t.Helper()
		wait.Until(t, "history to match "+strings.Join(want, ","), func() bool {
			history := toastHistory()
			if history == 0 {
				t.Fatal("no history")
			}
			defer release(history)
			appID := hstring(app)
			defer deleteHString(appID)
			got := toastGroups(history, appID, toastKey(n.ID))
			return slices.Equal(got, want)
		})
	}
	for _, g := range []string{"one", "one", "two"} {
		n.Group = g
		n.Body += "."
		if !service.showToast(n) {
			t.Fatal("show failed")
		}
		check(toastKey(g))
	}
	b.RemoveNotification(n.ID)
	check()
	if !service.showToast(n) {
		t.Fatal("show after removal failed")
	}
	check(toastKey(n.Group))
	b.RemoveAllNotifications()
	check()
}

// Read the actual payload stored by Windows, then ask the shell to open
// its URI as a click would. No popup or user interaction is needed.
func storedToast(t *testing.T, app string, direct bool) (string, string) {
	t.Helper()
	loadShareRT()
	history := toastHistory()
	if history == 0 {
		t.Fatal("no history")
	}
	defer release(history)
	h := hstring(app)
	defer deleteHString(h)
	var toast uintptr
	wait.Until(t, "passive toast in history", func() bool {
		list := toastList(history, h)
		if list == 0 {
			return false
		}
		defer release(list)
		return !failed(comCall(list, 6, 0, uintptr(unsafe.Pointer(&toast)))) && toast != 0
	})
	defer release(toast)
	var doc uintptr
	if failed(comCall(toast, 6, uintptr(unsafe.Pointer(&doc)))) || doc == 0 {
		t.Fatal("no toast content")
	}
	defer release(doc)
	serializerID := guid("5cc5b382-e6dd-4991-abef-06d8d2e7bd0c")
	serializer := queryInterface(doc, &serializerID)
	if serializer == 0 {
		t.Fatal("no XML serializer")
	}
	defer release(serializer)
	var raw uintptr
	if failed(comCall(serializer, 6, uintptr(unsafe.Pointer(&raw)))) {
		t.Fatal("GetXml failed")
	}
	defer deleteHString(raw)
	var content struct {
		Launch string `xml:"launch,attr"`
		Type   string `xml:"activationType,attr"`
		Action struct {
			URI  string `xml:"arguments,attr"`
			Type string `xml:"activationType,attr"`
		} `xml:"actions>action"`
	}
	if err := xml.Unmarshal([]byte(readHString(raw)), &content); err != nil {
		t.Fatal(err)
	}
	if direct {
		if content.Type != "foreground" || content.Action.Type != "background" {
			t.Fatal("unexpected live activation")
		}
	} else if content.Type != "protocol" || content.Action.Type != "protocol" || !strings.HasPrefix(content.Action.URI, strings.ToLower(app)+":") || !strings.HasPrefix(content.Launch, strings.ToLower(app)+":") {
		t.Fatal("unexpected toast activation")
	}
	return content.Launch, content.Action.URI
}

type toastCase struct{ cold, single, click, direct bool }

func TestToastActivationProcess(t *testing.T) { testToastProcess(t, toastCase{}) }
func TestToastColdStart(t *testing.T)         { testToastProcess(t, toastCase{cold: true}) }
func TestToastColdClick(t *testing.T)         { testToastProcess(t, toastCase{cold: true, click: true}) }
func TestToastSingleInstance(t *testing.T)    { testToastProcess(t, toastCase{single: true}) }
func TestToastLocalListener(t *testing.T)     { testToastProcess(t, toastCase{direct: true}) }

func testToastProcess(t *testing.T, tc toastCase) {
	if os.Getenv("MYGO_TEST_TOAST") != "1" {
		t.Skip("set MYGO_TEST_TOAST=1 on a desktop")
	}
	inMTA(t)
	id := rand.Text()
	app, class := toastid.Identity(id)
	dir := t.TempDir()
	exe := filepath.Join(dir, "MyGo Toast.exe")
	source := filepath.Join(dir, "main.go")
	code := fmt.Sprintf(`package main

import (
	"os"
	"strconv"

	"github.com/egoist/mygo"
)

func main() {
	exe, _ := os.Executable()
	mygo.App.SetName(%q)
	if %t && !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		os.WriteFile(exe+".leaked", []byte("internal URI reached OnSecondInstance"), 0600)
	})
	reply := func(id, action string) {
		os.WriteFile(exe+".reply", []byte(id+" "+action+" "+strconv.Itoa(os.Getpid())), 0600)
		mygo.App.Quit()
	}
	const direct = %t
	if !direct {
		mygo.App.OnNotificationAction(reply)
		mygo.App.OnNotificationClick(func(id string) { reply(id, "click") })
	}
	mygo.App.WhenReady(func() {
		if len(os.Args) != 1 {
			mygo.ClearNotifications()
			return
		}
		n := mygo.NewNotification(mygo.NotificationOptions{
			ID: "message", Title: "MyGo", Level: mygo.NotificationPassive,
			Actions: []mygo.NotificationAction{{ID: "reply", Title: "Reply"}},
		})
		if direct {
			n.OnAction(func(action string) { reply(n.ID(), action) })
		}
		if err := n.Show(); err != nil {
			panic(err)
		}
		os.WriteFile(exe+".ready", nil, 0600)
		if %t {
			mygo.App.Quit()
		}
	})
	if err := mygo.App.Run(); err != nil {
		panic(err)
	}
}`, id, tc.single, tc.direct, tc.cold)
	if err := os.WriteFile(source, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-ldflags", "-H=windowsgui", "-o", exe, source).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	defer regDeleteTree(hkeyCurrentUser, `Software\Classes\AppUserModelId\`+app)
	defer regDeleteTree(hkeyCurrentUser, schemeKey(strings.ToLower(app)))
	child := exec.CommandContext(wait.Context(t), exe)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if tc.cold {
		if err := child.Wait(); err != nil {
			t.Fatal(err)
		}
	} else {
		defer func() { child.Process.Kill(); child.Wait() }()
		wait.Until(t, "app ready", func() bool { _, err := os.Stat(exe + ".ready"); return err == nil })
	}
	root, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	svc := toastService{launchDir: filepath.Join(root, app, "ToastActions")}
	defer os.Remove(filepath.Join(root, app))
	defer os.Remove(svc.launchDir)
	defer svc.pruneLaunches(true)
	defer clearToastHistory(app)
	launch, action := storedToast(t, app, tc.direct)
	uri, want := action, "message reply "
	if tc.click {
		uri, want = launch, "message click "
	}
	if tc.direct {
		clsid := guid(class)
		iid := guid("53e31837-6600-4a81-9395-75cffe746f94")
		var callback uintptr
		if hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsid)), 0, 4, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&callback))); failed(hr) {
			t.Fatal(hresultError("live CoCreateInstance", hr))
		}
		defer release(callback)
		if hr := comCall(callback, 3, uintptr(unsafe.Pointer(u16(app))), uintptr(unsafe.Pointer(u16(action))), 0, 0); failed(hr) {
			t.Fatal(hresultError("Activate", hr))
		}
	} else if err := shellExecute("open", uri, ""); err != nil {
		t.Fatal(err)
	}
	wait.Until(t, "action delivery", func() bool {
		data, err := os.ReadFile(exe + ".reply")
		if err != nil || len(data) == 0 {
			return false
		}
		same := string(data) == fmt.Sprintf("%s%d", want, child.Process.Pid)
		if !strings.HasPrefix(string(data), want) || same == tc.cold {
			t.Fatalf("cold=%v: %s (first pid %d)", tc.cold, data, child.Process.Pid)
		}
		return os.Remove(exe) == nil
	})
	if _, err := os.Stat(exe + ".leaked"); !os.IsNotExist(err) {
		t.Error("internal URI reached OnSecondInstance")
	}
}

func TestToastRegistrationOwnership(t *testing.T) {
	app, class := toastid.Identity(rand.Text())
	scheme := schemeKey(strings.ToLower(app))
	command := scheme + `\shell\open\command`
	key := `Software\Classes\AppUserModelId\` + app
	defer regDeleteTree(hkeyCurrentUser, key)
	defer regDeleteTree(hkeyCurrentUser, scheme)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	register := func(path string) error { return registerToastApp(app, class, "test", path, true) }
	foreign := func() {
		if err := regSet(hkeyCurrentUser, command, "", "foreign"); err != nil {
			t.Fatal(err)
		}
		if register(exe) == nil {
			t.Fatal("accepted foreign command")
		}
		if got, _ := regGet(hkeyCurrentUser, command, ""); got != "foreign" {
			t.Fatal(got)
		}
	}
	foreign()
	if !toastClassMissing(key) {
		t.Fatal("left a partial registration")
	}
	if err := regDeleteTree(hkeyCurrentUser, scheme); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(t.TempDir(), "moved.exe")
	for _, path := range []string{old, exe, exe} {
		if err := register(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := regDeleteValue(hkeyCurrentUser, key, "MyGoExecutable"); err != nil {
		t.Fatal(err)
	}
	if err := register(exe); err != nil {
		t.Fatal("upgrade", err)
	}
	if err := registerToastApp(app, class, "test", exe, false); err != nil || !toastClassMissing(scheme) {
		t.Fatal("stale protocol after disabling cold launches", err)
	}
	if err := register(exe); err != nil {
		t.Fatal(err)
	}
	if register(old) == nil {
		t.Fatal("overwrote a live installation")
	}
	foreign()
}
