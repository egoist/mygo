//go:build linux && !android

package drm

import (
	"syscall"
	"unsafe"
)

// The kernel's generic ioctl numbers, those of every architecture Go builds
// for but MIPS and PowerPC.
const (
	iocNone  = 0
	iocWrite = 1
	iocRead  = 2
)

const drmMagic = 'd'

func ioc(dir, typ, nr, size uintptr) uintptr { return dir<<30 | size<<16 | typ<<8 | nr }

// Ioctl calls request with a pointer argument, again while interrupted.
func Ioctl(fd int, request uintptr, arg unsafe.Pointer) error {
	for {
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), request, uintptr(arg))
		switch errno {
		case 0:
			return nil
		case syscall.EINTR, syscall.EAGAIN:
		default:
			return errno
		}
	}
}

// ioctlInt is Ioctl for requests whose argument is a number.
func ioctlInt(fd int, request, value uintptr) error {
	for {
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), request, value)
		switch errno {
		case 0:
			return nil
		case syscall.EINTR, syscall.EAGAIN:
		default:
			return errno
		}
	}
}
