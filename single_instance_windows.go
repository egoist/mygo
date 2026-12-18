//go:build windows

package mygo

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	win "golang.org/x/sys/windows"
)

// sioAFUnixGetPeerPID is SIO_AF_UNIX_GETPEERPID from <afunix.h>:
// _WSAIOR(IOC_VENDOR, 256) == IOC_OUT (0x40000000) | IOC_VENDOR (0x18000000) | 256.
const sioAFUnixGetPeerPID = 0x58000100

// singleInstanceSocket returns a short per-user Unix socket path on Windows.
// Unix socket paths are limited to about 100 UTF-8 bytes; when the user's
// temporary folder is too long (for example with a long or non-ASCII username),
// 8.3 short paths and LocalAppData fallbacks are tried instead of "/tmp".
func singleInstanceSocket(name string) (path, old string, err error) {
	hash := singleInstanceHash(name)
	userTag := singleInstanceHash("sid\n" + currentWindowsUserKey())[:8]
	file := "m-" + userTag + "-" + hash + ".sock"

	tempDir := os.TempDir()
	localAppData, _ := win.KnownFolderPath(win.FOLDERID_LocalAppData, 0)
	userProfile, _ := win.KnownFolderPath(win.FOLDERID_Profile, 0)

	if tempDir != "" && (isWithinWindowsDir(tempDir, localAppData) || isWithinWindowsDir(tempDir, userProfile)) {
		if legacy := filepath.Join(tempDir, "mygo--1-"+hash+".sock"); len(legacy) < 100 {
			old = legacy
		}
	}

	var candidates []string
	addCandidate := func(dir string) {
		if dir == "" {
			return
		}
		dir = filepath.Clean(dir)
		candidates = append(candidates, dir)
		if short := windowsShortPath(dir); short != "" && short != dir {
			candidates = append(candidates, short)
		}
	}

	addCandidate(tempDir)
	if localAppData != "" {
		localTemp := filepath.Join(localAppData, "Temp")
		_ = os.MkdirAll(localTemp, 0o700)
		addCandidate(localTemp)
		addCandidate(localAppData)
	}

	seen := map[string]struct{}{}
	for _, dir := range candidates {
		key := strings.ToLower(dir)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		p := filepath.Join(dir, file)
		if len(p) >= 100 {
			continue
		}
		if fi, statErr := os.Stat(dir); statErr == nil && fi.IsDir() {
			return p, old, nil
		}
	}
	return "", "", fmt.Errorf("no Windows temporary directory short enough for Unix socket %q", file)
}

func currentWindowsUserKey() string {
	if tu, err := win.GetCurrentProcessToken().GetTokenUser(); err == nil && tu != nil && tu.User.Sid != nil {
		return tu.User.Sid.String()
	}
	return strings.ToLower(os.Getenv("USERNAME"))
}

func windowsShortPath(dir string) string {
	p, err := win.UTF16PtrFromString(dir)
	if err != nil {
		return ""
	}
	var buf [win.MAX_PATH]uint16
	n, err := win.GetShortPathName(p, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		return ""
	}
	if int(n) >= len(buf) {
		big := make([]uint16, n+1)
		n, err = win.GetShortPathName(p, &big[0], uint32(len(big)))
		if err != nil || n == 0 || int(n) >= len(big) {
			return ""
		}
		return win.UTF16ToString(big[:n])
	}
	return win.UTF16ToString(buf[:n])
}

func isWithinWindowsDir(path, root string) bool {
	if path == "" || root == "" {
		return false
	}
	rel, err := filepath.Rel(strings.ToLower(filepath.Clean(root)), strings.ToLower(filepath.Clean(path)))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// peerUser verifies that the process at the other end of conn runs as the
// same Windows user SID as the current process. Returning os.Getuid() (-1)
// satisfies peerRefused(conn, os.Getuid()); a different user returns an error.
func peerUser(conn net.Conn) (int, error) {
	sc, ok := conn.(syscall.Conn)
	if !ok {
		return -1, fmt.Errorf("%T is not a socket", conn)
	}
	raw, err := sc.SyscallConn()
	if err != nil {
		return -1, err
	}
	var (
		pid      uint32
		outLen   uint32
		ioctlErr error
	)
	if err := raw.Control(func(fd uintptr) {
		ioctlErr = win.WSAIoctl(
			win.Handle(fd),
			sioAFUnixGetPeerPID,
			nil, 0,
			(*byte)(unsafe.Pointer(&pid)), uint32(unsafe.Sizeof(pid)),
			&outLen,
			nil, 0,
		)
	}); err != nil {
		return -1, err
	}
	if ioctlErr != nil {
		if errors.Is(ioctlErr, win.WSAENOPROTOOPT) || errors.Is(ioctlErr, win.WSAEOPNOTSUPP) {
			return -1, errors.ErrUnsupported
		}
		return -1, ioctlErr
	}
	// afunix.sys writes the peer PID into pid but leaves cbBytesReturned at 0
	// (https://github.com/microsoft/WSL/issues/4676). Accept 0 or sizeof(pid)
	// as long as pid is non-zero.
	if (outLen != 0 && outLen != uint32(unsafe.Sizeof(pid))) || pid == 0 {
		return -1, fmt.Errorf("SIO_AF_UNIX_GETPEERPID returned invalid peer PID (pid=%d, outLen=%d)", pid, outLen)
	}

	proc, err := win.OpenProcess(win.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return -1, err
	}
	defer win.CloseHandle(proc)

	var peerToken win.Token
	if err := win.OpenProcessToken(proc, win.TOKEN_QUERY, &peerToken); err != nil {
		return -1, err
	}
	defer peerToken.Close()

	peerInfo, err := peerToken.GetTokenUser()
	if err != nil {
		return -1, err
	}
	selfInfo, err := win.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return -1, err
	}
	if !peerInfo.User.Sid.Equals(selfInfo.User.Sid) {
		return -1, fmt.Errorf("its process runs as Windows user %s", peerInfo.User.Sid.String())
	}
	return os.Getuid(), nil
}
