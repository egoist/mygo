//go:build linux && !android

package drm

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"strings"
	"syscall"
)

// What the input sources, this package's on evdev and package libinput's,
// share about the devices.

// GrabDevice keeps the events of the input device fd from the rest of the
// system.
func GrabDevice(fd int) error { return ioctlInt(fd, eviocgrab, 1) }

// IsFullKeyboard reports whether the evdev device fd advertises letter keys,
// so power/volume button devices are not grabbed off a virtual terminal.
func IsFullKeyboard(fd int) bool {
	f := evdevFile{fd: fd}
	keys := f.bits(func(n int) uintptr { return eviocgbit(evKey, n) }, keyBytes)
	return hasLetterKeys(keys)
}

// WatchInput returns an inotify descriptor, added to the epoll epfd, that
// tells of the devices plugged into dir and out of it, or -1 with an error.
func WatchInput(epfd int, dir string) (int, error) {
	ino, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		return -1, err
	}
	_, err = syscall.InotifyAddWatch(ino, dir, syscall.IN_CREATE|syscall.IN_ATTRIB|syscall.IN_DELETE)
	if err == nil {
		err = EpollAdd(epfd, ino)
	}
	if err != nil {
		syscall.Close(ino)
		return -1, err
	}
	return ino, nil
}

// ReadHotplug reads what ino, watching dir, tells: it calls plugged with the
// path of a device that appeared or whose permissions changed, and unplugged
// with that of one gone.
func ReadHotplug(ino int, dir string, plugged, unplugged func(path string)) {
	var buf [4096]byte
	for {
		n, err := syscall.Read(ino, buf[:])
		if err == syscall.EINTR {
			continue
		}
		if err != nil || n <= 0 {
			return
		}
		// struct inotify_event: wd, mask, cookie, len, then the name.
		for b := buf[:n]; len(b) >= syscall.SizeofInotifyEvent; {
			mask := binary.NativeEndian.Uint32(b[4:])
			size := syscall.SizeofInotifyEvent + int(binary.NativeEndian.Uint32(b[12:]))
			if size > len(b) {
				break
			}
			name, _, _ := bytes.Cut(b[syscall.SizeofInotifyEvent:size], []byte{0})
			b = b[size:]
			if !strings.HasPrefix(string(name), "event") {
				continue
			}
			path := filepath.Join(dir, string(name))
			if mask&syscall.IN_DELETE == 0 {
				plugged(path)
			} else {
				unplugged(path)
			}
		}
	}
}
