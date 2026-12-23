//go:build linux && !android

package drm

import (
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo/internal/inotify"
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/transfer"
)

// What a desktop provides and a lone display does not.

func (b *Backend) SetApplicationMenu(*platform.Menu)                          {}
func (b *Backend) PopupMenu(*platform.Menu, platform.Window, *platform.Point) {}
func (b *Backend) UpdateMenuItem(*platform.MenuItem)                          {}
func (b *Backend) App() platform.AppController                                { return app{b} }
func (b *Backend) Dialogs() platform.Dialogs                                  { return dialogs{} }
func (b *Backend) Clipboard() platform.Clipboard                              { return clipboard{&b.clipboard} }
func (b *Backend) Shell() platform.Shell                                      { return shell{} }
func (b *Backend) Screen() platform.Screen                                    { return screen{b} }
func (b *Backend) Theme() platform.Theme                                      { return theme{b} }
func (b *Backend) Power() platform.Power                                      { return power{} }
func (b *Backend) Network() platform.Network                                  { return network{} }
func (b *Backend) NowPlaying() platform.NowPlaying                            { return nowPlaying{} }
func (b *Backend) Secrets() platform.Secrets                                  { return secrets{} }
func (b *Backend) Applications() ([]platform.Application, error)              { return nil, platform.ErrUnsupported }

// ReplaceFile renames replacement over target, preserving the target's
// permissions and, where permitted, owner and group.
func (b *Backend) ReplaceFile(target, replacement string) error {
	if info, err := os.Stat(target); err == nil {
		if err := os.Chmod(replacement, info.Mode().Perm()|info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky)); err != nil {
			return err
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			_ = os.Lchown(replacement, int(st.Uid), int(st.Gid))
		}
	}
	return os.Rename(replacement, target)
}
func (b *Backend) RegisterHotkey(int, string, platform.HotkeyOptions) error {
	return platform.ErrUnsupported
}
func (b *Backend) UnregisterHotkey(int)         {}
func (b *Backend) NotificationsSupported() bool { return false }
func (b *Backend) WebViewAvailable() bool       { return false }
func (b *Backend) RemoveNotification(string)    {}
func (b *Backend) RemoveAllNotifications()      {}

func (b *Backend) NewFileWatch(notify func(platform.FileWatchNotice)) (platform.FileWatch, error) {
	return inotify.New(notify)
}

func (b *Backend) NewTray(string, platform.TrayHandler) (platform.Tray, error) {
	return nil, platform.ErrUnsupported
}

func (b *Backend) ShowNotification(_ *platform.Notification, done func(error)) {
	done(platform.ErrUnsupported)
}

type app struct{ b *Backend }

func (app) SetActivationPolicy(string)                        {}
func (app) Activate()                                         {}
func (app) AllowForeground()                                  {}
func (app) WithActivationToken(_ string, fn func())           { fn() }
func (app) Hide()                                             {}
func (app) Unhide()                                           {}
func (app) IsHidden() bool                                    { return false }
func (a app) IsActive() bool                                  { return a.b.top != nil && !a.b.suspended }
func (app) SetBadge(string)                                   {}
func (app) Badge() string                                     { return "" }
func (app) Bounce(bool) int                                   { return 0 }
func (app) CancelBounce(int)                                  {}
func (app) SetDockIcon([]byte) error                          { return platform.ErrUnsupported }
func (app) SetDockMenu(*platform.Menu)                        {}
func (app) ShowAboutPanel(platform.AboutPanelOptions)         {}
func (app) SavedLocale() (string, bool)                       { return "", false }
func (app) SaveLocale(string) bool                            { return false }
func (app) SetLanguages([]string, bool)                       {}
func (app) UnregisterURLScheme(string, string, string) error  { return platform.ErrUnsupported }
func (app) RegisterURLScheme(string, string, string) error    { return platform.ErrUnsupported }
func (app) IsURLSchemeRegistered(string, string, string) bool { return false }
func (app) SetOpenAtLogin(bool, string, string, string) error { return platform.ErrUnsupported }
func (app) OpenAtLogin(string, string, string) bool           { return false }
func (app) OpenedAtLogin() bool                               { return false }
func (app) Package() (platform.PackageInfo, bool)             { return platform.PackageInfo{}, false }
func (app) AddRecentDocument(string) error                    { return platform.ErrUnsupported }
func (app) ClearRecentDocuments() error                       { return platform.ErrUnsupported }
func (app) SetJumpList(platform.JumpList) error               { return platform.ErrUnsupported }

func (app) NewDataStore(platform.DataStoreOptions) (platform.DataStore, error) {
	return nil, platform.ErrUnsupported
}

func (app) ClearBrowsingData(_ platform.DataStore, _ platform.SiteData, done func(error)) {
	done(nil) // there is none
}

func (app) ListCookies(_ platform.DataStore, _ string, done func([]platform.Cookie, error)) {
	done(nil, platform.ErrUnsupported)
}
func (app) SetCookie(_ platform.DataStore, _ platform.Cookie, done func(error)) {
	done(platform.ErrUnsupported)
}
func (app) DeleteCookie(_ platform.DataStore, _ platform.CookieKey, done func(error)) {
	done(platform.ErrUnsupported)
}
func (app) ClearCookies(_ platform.DataStore, done func(error)) { done(platform.ErrUnsupported) }
func (app) CompileContentRules(_, _, _ string, done func(any, error)) {
	done(nil, platform.ErrUnsupported)
}

func (app) PreferredLanguages() []string {
	locale := envLocale("LC_MESSAGES")
	if locale == "" {
		return nil
	}
	var out []string
	for l := range strings.SplitSeq(os.Getenv("LANGUAGE"), ":") {
		if l != "" {
			out = append(out, l)
		}
	}
	return append(out, locale)
}

func (app) Region() platform.Region {
	return platform.Region{Locale: envLocale("LC_TIME"), FirstWeekday: -1}
}

func envLocale(category string) string {
	for _, env := range []string{"LC_ALL", category, "LANG"} {
		if v := os.Getenv(env); v != "" {
			if v == "C" || v == "POSIX" || strings.HasPrefix(v, "C.") {
				return ""
			}
			return v
		}
	}
	return ""
}

type dialogs struct{}

func (dialogs) ShowOpenDialog(_ platform.Window, _ *platform.OpenDialogOptions, cb func([]string, error)) {
	cb(nil, platform.ErrUnsupported)
}
func (dialogs) ShowSaveDialog(_ platform.Window, _ *platform.SaveDialogOptions, cb func(string, error)) {
	cb("", platform.ErrUnsupported)
}
func (dialogs) ShowMessageBox(_ platform.Window, _ *platform.MessageBoxOptions, cb func(platform.MessageBoxResult, error)) {
	cb(platform.MessageBoxResult{}, platform.ErrUnsupported)
}

// clipboardData is the app's own clipboard: there is nothing to share it
// with.
type clipboardData struct {
	data     transfer.Data
	released func()
}

func (c *clipboardData) release() {
	if fn := c.released; fn != nil {
		c.released = nil
		fn()
	}
}

type clipboard struct{ c *clipboardData }

func (clipboard) WatchChanges(func()) (func(), error) { return nil, platform.ErrUnsupported }
func (c clipboard) Formats() []transfer.Format        { return c.c.data.Formats() }

func (c clipboard) ReadData(formats []transfer.Format) (transfer.Data, error) {
	if len(formats) == 0 {
		if formats = c.Formats(); len(formats) == 0 {
			return transfer.Data{}, nil
		}
	}
	return c.c.data.Materialize(formats)
}

func (c clipboard) WriteData(d transfer.Data, _ bool, released func()) error {
	previous := c.c.released
	c.c.data, c.c.released = d, released
	if previous != nil {
		previous()
	}
	if len(d.Formats()) == 0 {
		c.c.release()
	}
	return nil
}

func (c clipboard) Flush() error {
	if len(c.Formats()) == 0 {
		return nil
	}
	d, err := c.ReadData(nil)
	if err != nil {
		return err
	}
	c.c.data = d
	c.c.release()
	return nil
}

func (c clipboard) Close() {
	if c.c.released != nil {
		c.c.data = transfer.Data{}
		c.c.release()
	}
}

func (c clipboard) read(f transfer.Format) []byte {
	b, _ := c.c.data.Read(f)
	return b
}

func (c clipboard) write(f transfer.Format, b []byte) error {
	return c.WriteData(transfer.New(transfer.NewItem(transfer.Bytes(f, b))), false, nil)
}

func (c clipboard) ReadText() string            { return string(c.read(transfer.Text)) }
func (c clipboard) WriteText(s string)          { _ = c.WriteData(transfer.TextData(s), false, nil) }
func (c clipboard) ReadHTML() string            { return string(c.read(transfer.HTML)) }
func (c clipboard) WriteHTML(s string)          { _ = c.write(transfer.HTML, []byte(s)) }
func (c clipboard) ReadImage() []byte           { return c.read(transfer.PNG) }
func (c clipboard) WriteImage(png []byte) error { return c.write(transfer.PNG, png) }
func (c clipboard) Clear()                      { _ = c.WriteData(transfer.Data{}, false, nil) }

func (c clipboard) AvailableFormats() []string {
	var out []string
	for _, f := range c.Formats() {
		out = append(out, string(f))
	}
	return out
}

type shell struct{}

func (shell) OpenExternal(string) error              { return platform.ErrUnsupported }
func (shell) OpenPath(string) error                  { return platform.ErrUnsupported }
func (shell) ShowItemInFolder(string)                {}
func (shell) RevealItem(_ string, done func(error))  { done(platform.ErrUnsupported) }
func (shell) TrashItem(string) error                 { return platform.ErrUnsupported }
func (shell) TrashItemResult(string) (string, error) { return "", platform.ErrUnsupported }
func (shell) PreviewItem(string) error               { return platform.ErrUnsupported }
func (shell) Beep()                                  {}
func (shell) FileIcon(string, int) ([]byte, error)   { return nil, platform.ErrUnsupported }
func (shell) TypeIcon(string, int) ([]byte, error)   { return nil, platform.ErrUnsupported }
func (shell) OpenApplication(string) error           { return platform.ErrUnsupported }
func (shell) DefaultApp(string) (platform.Application, error) {
	return platform.Application{}, platform.ErrUnsupported
}

type screen struct{ b *Backend }

// Displays returns the panel drawn on.
func (s screen) Displays() []platform.Display {
	b := s.b
	if b.card == nil {
		return nil
	}
	return []platform.Display{{
		ID: 1, Label: b.sel.name, Bounds: b.bounds(), WorkArea: b.bounds(), ScaleFactor: b.scale,
		Rotation: b.geom.rot, Internal: isInternal(b.sel.connector.typ), Primary: true,
	}}
}

func (s screen) CursorPoint() platform.Point {
	if t := s.b.seat; t != nil {
		return platform.Point{X: int(t.x), Y: int(t.y)}
	}
	return platform.Point{}
}

type theme struct{ b *Backend }

// IsDark reports the appearance the app chose, light by default.
func (t theme) IsDark() bool { return t.b.themeSource == "dark" }

func (t theme) SetSource(source string) {
	dark := t.IsDark()
	t.b.themeSource = source
	if t.IsDark() != dark && t.b.h != nil {
		t.b.h.ThemeChanged()
	}
}

func (theme) UIFont() string                        { return "" }
func (theme) FontRendering() platform.FontRendering { return platform.FontRendering{} }
func (theme) Preferences() platform.Preferences     { return platform.Preferences{} }

type power struct{}

func (power) Watch()                        {}
func (power) KeepAwake(bool, string) func() { return func() {} }
func (power) KeepRunning(string) func()     { return func() {} }
func (power) OnBattery() bool               { return false }
func (power) IdleTime() time.Duration       { return 0 }

type network struct{}

func (network) Watch()                         {}
func (network) Status() platform.NetworkStatus { return platform.NetworkStatus{} }

type nowPlaying struct{}

func (nowPlaying) Set(*platform.NowPlayingInfo) {}

type secrets struct{}

func (secrets) SetSecret(string, string, []byte, platform.SecretOptions) error {
	return platform.ErrUnsupported
}
func (secrets) Secret(string, string, string) ([]byte, error) { return nil, platform.ErrUnsupported }
func (secrets) DeleteSecret(string, string) error             { return platform.ErrUnsupported }

var (
	_ platform.Backend              = (*Backend)(nil)
	_ platform.ExitBackend          = (*Backend)(nil)
	_ platform.SignalRestoreBackend = (*Backend)(nil)
)
