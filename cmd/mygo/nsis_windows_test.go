//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/wait"
)

var (
	user32DLL             = syscall.NewLazyDLL("user32.dll")
	procEnumWindows       = user32DLL.NewProc("EnumWindows")
	procGetWindowPID      = user32DLL.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible   = user32DLL.NewProc("IsWindowVisible")
	procIsWindowEnabled   = user32DLL.NewProc("IsWindowEnabled")
	procGetDlgItem        = user32DLL.NewProc("GetDlgItem")
	procGetWindowTextW    = user32DLL.NewProc("GetWindowTextW")
	procPostMessageW      = user32DLL.NewProc("PostMessageW")
	enumWindowsMu         sync.Mutex
	enumWindowsTargetPID  uint32
	enumWindowsFound      []uintptr
	enumWindowsCallbackFn = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		var pid uint32
		procGetWindowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == enumWindowsTargetPID {
			vis, _, _ := procIsWindowVisible.Call(hwnd)
			if vis != 0 {
				enumWindowsFound = append(enumWindowsFound, hwnd)
			}
		}
		return 1
	})
)

func visibleWindowsOfPID(pid int) []uintptr {
	enumWindowsMu.Lock()
	defer enumWindowsMu.Unlock()
	enumWindowsTargetPID = uint32(pid)
	enumWindowsFound = nil
	procEnumWindows.Call(enumWindowsCallbackFn, 0)
	out := make([]uintptr, len(enumWindowsFound))
	copy(out, enumWindowsFound)
	return out
}

func dlgItemEnabled(dlg uintptr, id int) (uintptr, bool) {
	item, _, _ := procGetDlgItem.Call(dlg, uintptr(id))
	if item == 0 {
		return 0, false
	}
	en, _, _ := procIsWindowEnabled.Call(item)
	return item, en != 0
}

func windowText(hwnd uintptr) string {
	var buf [512]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

func clickDlgButton(dlg uintptr, id int, btn uintptr) {
	const wmCommand = 0x0111
	procPostMessageW.Call(dlg, wmCommand, uintptr(id), btn)
}

// TestWindowsInstallerCloseAppCancel checks that declining the close-app
// prompt during an interactive install or uninstall exits cleanly with
// exit code 1 instead of leaving the installer stuck on the abort page,
// and leaves the running app untouched.
func TestWindowsInstallerCloseAppCancel(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("builds amd64 installer")
	}
	_, _, artifacts := buildTestInstaller(t, map[string]string{
		"main.go":   "package main\n\nimport \"time\"\n\nfunc main() { time.Sleep(10 * time.Minute) }\n",
		"mygo.json": `{"name": "CloseCancel Test", "identifier": "com.example.closecanceltest", "version": "1.0.0"}`,
	})
	setup := artifacts[len(artifacts)-1]
	install := filepath.Join(t.TempDir(), "CloseCancelTest")
	if out, err := exec.Command(setup, "/S", "/D="+install).CombinedOutput(); err != nil {
		t.Fatalf("silent install: %v\n%s", err, out)
	}
	t.Cleanup(func() { uninstall(t, install) })

	app := exec.Command(filepath.Join(install, "CloseCancel Test.exe"))
	if err := app.Start(); err != nil {
		t.Fatalf("starting installed app: %v", err)
	}
	var appErr error
	appDone := make(chan struct{})
	go func() {
		appErr = app.Wait()
		close(appDone)
	}()
	t.Cleanup(func() {
		select {
		case <-appDone:
		default:
			_ = app.Process.Kill()
			<-appDone
		}
	})

	const wantPrompt = "CloseCancel Test is running. Close it to continue?"

	runAndCancel := func(name, exe string, args ...string) {
		t.Helper()
		cmd := exec.Command(exe, args...)
		if err := cmd.Start(); err != nil {
			t.Fatalf("%s: start: %v", name, err)
		}
		var waitErr error
		done := make(chan struct{})
		go func() {
			waitErr = cmd.Wait()
			close(done)
		}()
		t.Cleanup(func() {
			select {
			case <-done:
			default:
				_ = cmd.Process.Kill()
				<-done
			}
		})

		var mainHwnd, okBtn uintptr
		wait.Until(t, name+" wizard page", func() bool {
			for _, h := range visibleWindowsOfPID(cmd.Process.Pid) {
				if btn, ok := dlgItemEnabled(h, 1); ok {
					mainHwnd, okBtn = h, btn
					return true
				}
			}
			return false
		})
		clickDlgButton(mainHwnd, 1, okBtn)

		var msgHwnd, cancelBtn uintptr
		wait.Until(t, name+" close-app prompt", func() bool {
			for _, h := range visibleWindowsOfPID(cmd.Process.Pid) {
				if h == mainHwnd {
					continue
				}
				if btn, ok := dlgItemEnabled(h, 2); ok {
					msgHwnd, cancelBtn = h, btn
					return true
				}
			}
			return false
		})
		if textHwnd, _, _ := procGetDlgItem.Call(msgHwnd, 0xFFFF); textHwnd != 0 {
			if got := windowText(textHwnd); !strings.Contains(got, wantPrompt) {
				t.Errorf("%s prompt = %q, want %q", name, got, wantPrompt)
			}
		}
		clickDlgButton(msgHwnd, 2, cancelBtn)

		wait.For(t, name+" to exit after declining close-app prompt", done)
		var exitErr *exec.ExitError
		if !errors.As(waitErr, &exitErr) || exitErr.ExitCode() != 1 {
			t.Errorf("%s exited with %v, want exit code 1", name, waitErr)
		}
		select {
		case <-appDone:
			t.Fatalf("%s closed the running app (%v) after user clicked Cancel", name, appErr)
		default:
		}
	}

	runAndCancel("installer", setup, "/D="+install)
	runAndCancel("uninstaller", filepath.Join(install, "Uninstall.exe"), "_?="+install)

	if _, err := os.Stat(filepath.Join(install, "CloseCancel Test.exe")); err != nil {
		t.Errorf("uninstaller removed the app after user clicked Cancel: %v", err)
	}
}

// TestWindowsInstallerQuitsApp checks that the installer and the uninstaller
// have an app without windows, as one in the tray, quit as when the session
// ends, so that its OnQuit listeners save what they must, rather than end
// its process.
func TestWindowsInstallerQuitsApp(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("builds amd64 installer")
	}
	_, _, artifacts := buildTestInstaller(t, map[string]string{
		"main.go": `package main

import (
	"os"

	"github.com/egoist/mygo"
)

func main() {
	mygo.App.OnWindowAllClosed(func() {}) // runs without windows
	mygo.App.OnReady(func() { os.WriteFile(os.Getenv("QUIT_TEST_READY"), nil, 0o644) })
	mygo.App.OnQuit(func() { os.WriteFile(os.Getenv("QUIT_TEST_SAVED"), nil, 0o644) })
	if err := mygo.App.Run(); err != nil {
		os.Exit(3)
	}
}
`,
		"mygo.json": `{"name": "Quit Test", "identifier": "com.example.quittest", "version": "1.0.0"}`,
	})
	setup := artifacts[len(artifacts)-1]
	install := filepath.Join(t.TempDir(), "Quit Test")
	run := func(exe string, args ...string) {
		t.Helper()
		// The last argument, a folder, is not quoted: NSIS takes the rest of
		// the command line, spaces and all.
		cmd := exec.Command(exe)
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + exe + `" ` + strings.Join(args, " ")}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", filepath.Base(exe), err, out)
		}
	}
	run(setup, "/S", "/D="+install)
	t.Cleanup(func() {
		if _, err := os.Stat(filepath.Join(install, "Uninstall.exe")); err == nil {
			uninstall(t, install)
		}
	})

	for _, step := range []struct {
		name, exe, dir string
	}{
		{"installer", setup, "/D=" + install},
		// _?= keeps the uninstaller in its folder, so that it is waited for.
		{"uninstaller", filepath.Join(install, "Uninstall.exe"), "_?=" + install},
	} {
		dir := t.TempDir()
		ready, saved := filepath.Join(dir, "ready"), filepath.Join(dir, "saved")
		app := exec.Command(filepath.Join(install, "Quit Test.exe"))
		app.Env = append(os.Environ(), "QUIT_TEST_READY="+ready, "QUIT_TEST_SAVED="+saved)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		var appErr error
		done := make(chan struct{})
		go func() {
			appErr = app.Wait()
			close(done)
		}()
		t.Cleanup(func() {
			_ = app.Process.Kill()
			<-done
		})
		wait.Until(t, "the app to start", func() bool {
			_, err := os.Stat(ready)
			return err == nil
		})
		run(step.exe, "/S", step.dir)
		wait.For(t, "the app to exit", done)
		if appErr != nil {
			t.Errorf("the %s ended the app: %v", step.name, appErr)
		}
		if _, err := os.Stat(saved); err != nil {
			t.Errorf("the app's OnQuit listeners did not run for the %s", step.name)
		}
	}
}
