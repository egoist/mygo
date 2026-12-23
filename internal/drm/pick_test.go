//go:build linux && !android

package drm

import (
	"math"
	"strings"
	"syscall"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func TestPickOutputAndScale(t *testing.T) {
	if got := connectorName(connectorHDMIA, 1); got != "HDMI-A-1" {
		t.Errorf("connectorName = %q", got)
	}
	if got := connectorName(connectorDSI, 2); got != "DSI-2" {
		t.Errorf("connectorName = %q", got)
	}

	small := drmModeModeInfo{Hdisplay: 640, Vdisplay: 480, Vrefresh: 60}
	preferred := drmModeModeInfo{Hdisplay: 1920, Vdisplay: 1080, Vrefresh: 60, Type: modeTypePreferred}
	other := drmModeModeInfo{Hdisplay: 1280, Vdisplay: 720, Vrefresh: 50}
	modes := []drmModeModeInfo{small, preferred, other}
	if m, ok := pickMode(modes, &other); !ok || m != other {
		t.Errorf("the active mode is kept: %v", m)
	}
	unknown := drmModeModeInfo{Hdisplay: 800, Vdisplay: 600}
	if m, _ := pickMode(modes, &unknown); m != preferred {
		t.Errorf("an active mode the connector lacks gives way to the preferred: %v", m)
	}
	if m, _ := pickMode([]drmModeModeInfo{small, other}, nil); m != small {
		t.Errorf("without a preferred mode the first is taken: %v", m)
	}
	if _, ok := pickMode(nil, nil); ok {
		t.Error("no modes, no mode")
	}

	if got := refreshRate(drmModeModeInfo{Vrefresh: 60}); got != 60 {
		t.Errorf("vrefresh = %v", got)
	}
	if got := refreshRate(drmModeModeInfo{Clock: 148500, Htotal: 2200, Vtotal: 1125}); math.Abs(got-60) > 0.01 {
		t.Errorf("computed refresh = %v", got)
	}

	for _, c := range []struct {
		name     string
		override float64
		typ      uint32
		mmW, mmH uint32
		w, h     int
		want     float64
	}{
		{"override", 1.75, connectorDSI, 68, 147, 1080, 2340, 1.75},
		{"phone", 0, connectorDSI, 68, 147, 1080, 2340, 2.5},
		{"laptop", 0, connectorEDP, 294, 165, 1920, 1080, 1},
		{"external", 0, connectorHDMIA, 68, 147, 1080, 2340, 1},
		{"no size", 0, connectorDSI, 0, 0, 1080, 2340, 1},
		{"low density", 0, connectorLVDS, 600, 340, 800, 480, 1},
		{"clamped", 0, connectorDPI, 20, 20, 2000, 2000, 4},
	} {
		if got := outputScale(c.override, c.typ, c.mmW, c.mmH, c.w, c.h); got != c.want {
			t.Errorf("%s: scale = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSelectOutput(t *testing.T) {
	noKMS := newFakeCard(t)
	noKMS.errs["Resources"] = syscall.EOPNOTSUPP
	good := newFakeCard(t)
	off := good.conns[30]
	off.id, off.typ, off.connection = 31, connectorDSI, 2
	good.conns[31] = off
	good.res.connectors = []uint32{31, 30}

	sys := &fakeSystem{cardPaths: []string{"/dev/dri/card0", "/dev/dri/card1"}, byPath: map[string]*fakeCard{"/dev/dri/card0": noKMS, "/dev/dri/card1": good}}
	c, path, sel, err := openOutput(sys, platform.LinuxDisplay{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if c != card(good) || path != "/dev/dri/card1" || sel.name != "HDMI-A-1" || sel.crtc != 40 || sel.mode != testMode {
		t.Errorf("selected %q %q crtc %d mode %v", path, sel.name, sel.crtc, sel.mode)
	}
	if !noKMS.closed {
		t.Error("a card passed over stays open")
	}
	if good.count("CreateDumb") != 1 || good.count("DestroyDumb") != 1 {
		t.Errorf("dumb buffers are probed and freed: %v", good.log)
	}

	_, _, _, err = openOutput(sys, platform.LinuxDisplay{Connector: "eDP-1"}, true)
	if err == nil || !strings.Contains(err.Error(), "HDMI-A-1") || !strings.Contains(err.Error(), "DSI-1") {
		t.Errorf("an unknown connector lists the available ones: %v", err)
	}
	_, _, _, err = openOutput(sys, platform.LinuxDisplay{Connector: "DSI-1"}, true)
	if err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Errorf("a disconnected connector: %v", err)
	}

	denied := &fakeSystem{cardPaths: []string{"/dev/dri/card0"}, openErr: syscall.EACCES}
	_, _, _, err = openOutput(denied, platform.LinuxDisplay{}, true)
	if err == nil || !strings.Contains(err.Error(), "video") {
		t.Errorf("a permission error names the video group: %v", err)
	}
	_, _, _, err = openOutput(&fakeSystem{}, platform.LinuxDisplay{}, true)
	if err == nil {
		t.Error("no cards is an error")
	}

	noDumb := newFakeCard(t)
	noDumb.errs["CreateDumb"] = syscall.ENOTTY
	one := &fakeSystem{cardPaths: []string{"/dev/dri/card0"}, byPath: map[string]*fakeCard{"/dev/dri/card0": noDumb}}
	if _, _, _, err = openOutput(one, platform.LinuxDisplay{}, true); err == nil {
		t.Error("a card without dumb buffers cannot draw on the CPU")
	}
	if _, _, _, err = openOutput(one, platform.LinuxDisplay{}, false); err != nil {
		t.Errorf("but can on the GPU: %v", err)
	}
	// An explicit device is the only one opened.
	sys.opened = nil
	if _, _, _, err = openOutput(sys, platform.LinuxDisplay{Device: "/dev/dri/card1"}, true); err != nil || len(sys.opened) != 1 {
		t.Errorf("opened %v: %v", sys.opened, err)
	}
}

func TestFindCRTCPrefersUnused(t *testing.T) {
	c := newFakeCard(t)
	c.res.crtcs = []uint32{40, 41}
	c.crtcs = map[uint32]crtcState{
		40: {id: 40, fbID: 7, modeValid: true, mode: testMode},
		41: {id: 41, modeValid: false},
	}
	c.encs[20] = encoder{id: 20, crtcID: 0, possibleCrtcs: 0b11}
	conn := c.conns[30]
	conn.encoderID = 0
	crtc, _, err := findCRTC(c, c.res, conn)
	if err != nil || crtc != 41 {
		t.Fatalf("findCRTC = %d, %v; want unused CRTC 41", crtc, err)
	}
}
