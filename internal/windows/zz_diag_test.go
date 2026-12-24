//go:build windows && (amd64 || arm64)

package windows

import (
	"encoding/binary"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// zzRecords lists the $I records whose path is under dir, and what could not be read.
func zzRecords(t *testing.T, dir string) (names, bad []string) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	long, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	infos, err := filepath.Glob(filepath.Join(filepath.VolumeName(dir)+`\`, "$Recycle.Bin", u.Uid, "$I*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range infos {
		b, err := os.ReadFile(info)
		if err != nil {
			bad = append(bad, filepath.Base(info)+": "+err.Error())
			continue
		}
		if len(b) < 28 || binary.LittleEndian.Uint64(b) != 2 {
			bad = append(bad, filepath.Base(info)+": short or another version")
			continue
		}
		n := int(binary.LittleEndian.Uint32(b[24:]))
		if len(b) < 28+2*n {
			bad = append(bad, filepath.Base(info)+": cut")
			continue
		}
		name := make([]uint16, n)
		for i := range name {
			name[i] = binary.LittleEndian.Uint16(b[28+2*i:])
		}
		if s := syscall.UTF16ToString(name); strings.HasPrefix(strings.ToLower(s), strings.ToLower(long)) {
			names = append(names, filepath.Base(info)+" "+s[len(long):])
		}
	}
	return names, bad
}

func zzHas(names []string, rel string) bool {
	for _, n := range names {
		if strings.HasSuffix(n, " "+rel) {
			return true
		}
	}
	return false
}

func zzMake(t *testing.T, dir string) string {
	folder := filepath.Join(dir, "folder")
	if err := os.MkdirAll(filepath.Join(folder, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "inner", "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	return folder
}

func zzOpen(t *testing.T, path string, access, share uint32) syscall.Handle {
	h, err := syscall.CreateFile((*uint16)(unsafe.Pointer(u16(path))), access, share, nil, syscall.OPEN_EXISTING, 0x02000000, 0)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// zzReport prints what the shell said, and the bin's records now and later.
func zzReport(t *testing.T, dir string) {
	t.Logf("trace:\n  %s", strings.Join(zzTrace, "\n  "))
	for i := range 8 {
		names, bad := zzRecords(t, dir)
		t.Logf("%d ms: records %q bad %q", i*400, names, bad)
		time.Sleep(400 * time.Millisecond)
	}
}

func zzCom(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	procCoInitializeEx.Call(0, coinitApartmentThreaded)
}

// What the shell does with a folder something inside of which is open.
func TestZZHeld(t *testing.T) {
	zzCom(t)
	const all = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	for _, tc := range []struct {
		name, rel     string
		access, share uint32
		hold          time.Duration
	}{
		{"nothing held", "", 0, 0, 0},
		{"a.txt, all shares", `inner\a.txt`, syscall.GENERIC_READ, all, -1},
		{"a.txt, no share delete", `inner\a.txt`, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, -1},
		{"inner, all shares", `inner`, 1, all, -1},
		{"folder, all shares", ``, 1, all, -1},
		{"folder, no share delete", ``, 1, syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE, -1},
		{"a.txt, all shares, 30ms", `inner\a.txt`, syscall.GENERIC_READ, all, 30 * time.Millisecond},
		{"inner, all shares, 30ms", `inner`, 1, all, 30 * time.Millisecond},
		{"a.txt, all shares, 300ms", `inner\a.txt`, syscall.GENERIC_READ, all, 300 * time.Millisecond},
	} {
		dir := t.TempDir()
		folder := zzMake(t, dir)
		var h syscall.Handle
		if tc.hold != 0 {
			h = zzOpen(t, filepath.Join(folder, tc.rel), tc.access, tc.share)
			if tc.hold > 0 {
				time.AfterFunc(tc.hold, func() { syscall.CloseHandle(h) })
			}
		}
		start := time.Now()
		result, err := trashItem(folder)
		took := time.Since(start)
		_, stat := os.Stat(folder)
		names, bad := zzRecords(t, dir)
		var inside []string
		if result != "" {
			filepath.WalkDir(result, func(p string, _ os.DirEntry, err error) error {
				inside = append(inside, strings.TrimPrefix(p, result))
				return nil
			})
		}
		if tc.hold < 0 {
			syscall.CloseHandle(h)
		}
		_, after := os.Stat(folder)
		t.Logf("%s: err=%v took=%v result=%s inside=%q\n  folder there: %t, after closing: %t; records %q; bad %q", tc.name, err, took, filepath.Base(result), inside, stat == nil, after == nil, names, bad)
		t.Logf("  trace:\n    %s", strings.Join(zzTrace, "\n    "))
	}
}

// How often the plain case has no record, and whether it comes later.
func TestZZMany(t *testing.T) {
	zzCom(t)
	missed := 0
	end := time.Now().Add(4 * time.Minute)
	n := 0
	for ; time.Now().Before(end); n++ {
		dir := t.TempDir()
		folder := zzMake(t, dir)
		result, err := trashItem(folder)
		names, bad := zzRecords(t, dir)
		if err == nil && zzHas(names, `\folder`) {
			continue
		}
		missed++
		t.Logf("%d: err=%v result=%s records %q bad %q\n  %s", n, err, result, names, bad, strings.Join(zzTrace, "\n  "))
		for i := range 6 {
			time.Sleep(200 * time.Millisecond)
			names, bad = zzRecords(t, dir)
			t.Logf("   %d ms: records %q bad %q", (i+1)*200, names, bad)
		}
		if missed == 12 {
			break
		}
	}
	t.Logf("%d of %d without a record", missed, n)
}
