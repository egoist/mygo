//go:build linux && !android

package drm

import (
	"strconv"
	"testing"
	"unsafe"
)

// The expected values come from the kernel's uapi headers.
func TestABISizes(t *testing.T) {
	event := uintptr(16)
	if strconv.IntSize == 64 {
		event = 24
	}
	sizes := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"drmModeCardRes", unsafe.Sizeof(drmModeCardRes{}), 64},
		{"drmModeGetConnector", unsafe.Sizeof(drmModeGetConnector{}), 80},
		{"drmModeModeInfo", unsafe.Sizeof(drmModeModeInfo{}), 68},
		{"drmModeGetEncoder", unsafe.Sizeof(drmModeGetEncoder{}), 20},
		{"drmModeCrtc", unsafe.Sizeof(drmModeCrtc{}), 104},
		{"drmModeCreateDumb", unsafe.Sizeof(drmModeCreateDumb{}), 32},
		{"drmModeMapDumb", unsafe.Sizeof(drmModeMapDumb{}), 16},
		{"drmModeDestroyDumb", unsafe.Sizeof(drmModeDestroyDumb{}), 4},
		{"drmModeFBCmd", unsafe.Sizeof(FBCmd{}), 28},
		{"drmModeCrtcPageFlip", unsafe.Sizeof(drmModeCrtcPageFlip{}), 24},
		{"drmModeFBDirtyCmd", unsafe.Sizeof(drmModeFBDirtyCmd{}), 24},
		{"drmModeCursor2", unsafe.Sizeof(drmModeCursor2{}), 36},
		{"drmEventVblank", unsafe.Sizeof(drmEventVblank{}), 32},
		{"inputEvent", unsafe.Sizeof(inputEvent{}), event},
		{"inputAbsInfo", unsafe.Sizeof(absInfo{}), 24},
		{"vtMode", unsafe.Sizeof(vtMode{}), 8},
		{"vtStat", unsafe.Sizeof(vtStat{}), 6},
	}
	for _, s := range sizes {
		if s.got != s.want {
			t.Errorf("sizeof %s = %d, want %d", s.name, s.got, s.want)
		}
	}
	codes := []struct {
		name      string
		got, want uintptr
	}{
		{"SET_MASTER", ioctlSetMaster, 0x641e},
		{"DROP_MASTER", ioctlDropMaster, 0x641f},
		{"GETRESOURCES", ioctlModeGetResources, 0xc04064a0},
		{"GETCRTC", ioctlModeGetCRTC, 0xc06864a1},
		{"SETCRTC", ioctlModeSetCRTC, 0xc06864a2},
		{"GETENCODER", ioctlModeGetEncoder, 0xc01464a6},
		{"GETCONNECTOR", ioctlModeGetConnector, 0xc05064a7},
		{"ADDFB", IoctlAddFB, 0xc01c64ae},
		{"RMFB", IoctlRmFB, 0xc00464af},
		{"PAGE_FLIP", ioctlModePageFlip, 0xc01864b0},
		{"DIRTYFB", ioctlModeDirtyFB, 0xc01864b1},
		{"CREATE_DUMB", ioctlModeCreateDumb, 0xc02064b2},
		{"MAP_DUMB", ioctlModeMapDumb, 0xc01064b3},
		{"DESTROY_DUMB", ioctlModeDestroyDumb, 0xc00464b4},
		{"CURSOR2", ioctlModeCursor2, 0xc02464bb},
		{"EVIOCGNAME", eviocgname(256), 0x81004506},
		{"EVIOCGPROP", eviocgprop(4), 0x80044509},
		{"EVIOCGMTSLOTS", eviocgmtslots(64), 0x8040450a},
		{"EVIOCGKEY", eviocgkey(96), 0x80604518},
		{"EVIOCGBIT", eviocgbit(evKey, 96), 0x80604521},
		{"EVIOCGABS", eviocgabs(absMTSlot), 0x8018456f},
		{"EVIOCGRAB", eviocgrab, 0x40044590},
		{"EVIOCSCLOCKID", eviocsclockid, 0x400445a0},
	}
	for _, c := range codes {
		if c.got != c.want {
			t.Errorf("ioctl %s = %#x, want %#x", c.name, c.got, c.want)
		}
	}
}
