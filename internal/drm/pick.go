//go:build linux && !android

package drm

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/internal/platform"
)

// Connector types of drm_mode.h.
const (
	connectorLVDS  = 7
	connectorHDMIA = 11
	connectorEDP   = 14
	connectorDSI   = 16
	connectorDPI   = 17
)

// connectorTypes are the kernel's names, as in /sys/class/drm.
var connectorTypes = []string{
	"Unknown", "VGA", "DVI-I", "DVI-D", "DVI-A", "Composite", "SVIDEO", "LVDS", "Component", "DIN",
	"DP", "HDMI-A", "HDMI-B", "TV", "eDP", "Virtual", "DSI", "DPI", "Writeback", "SPI", "USB",
}

func connectorName(typ, typeID uint32) string {
	if typ >= uint32(len(connectorTypes)) {
		typ = 0
	}
	return fmt.Sprintf("%s-%d", connectorTypes[typ], typeID)
}

// isInternal reports whether a connector type is that of a built-in panel.
func isInternal(typ uint32) bool {
	return typ == connectorLVDS || typ == connectorEDP || typ == connectorDSI || typ == connectorDPI
}

// refreshRate returns how many times a second a mode shows a frame.
func refreshRate(m drmModeModeInfo) float64 {
	if m.Vrefresh > 0 {
		return float64(m.Vrefresh)
	}
	if total := float64(m.Htotal) * float64(m.Vtotal); total > 0 && m.Clock > 0 {
		return float64(m.Clock) * 1000 / total
	}
	return 60
}

// sameTiming reports whether two modes drive a display alike, whatever
// their names and types.
func sameTiming(a, b drmModeModeInfo) bool {
	a.Name, a.Type = b.Name, b.Type
	return a == b
}

// pickMode keeps the mode showing now if the connector has it, else takes
// the preferred one, else the first.
func pickMode(modes []drmModeModeInfo, current *drmModeModeInfo) (drmModeModeInfo, bool) {
	if len(modes) == 0 {
		return drmModeModeInfo{}, false
	}
	if current != nil {
		for _, m := range modes {
			if sameTiming(m, *current) {
				return m, true
			}
		}
	}
	for _, m := range modes {
		if m.Type&modeTypePreferred != 0 {
			return m, true
		}
	}
	return modes[0], true
}

// outputScale is the device pixels of a DIP: override if set, else for a
// built-in panel its density over 160 dpi in quarters, from 1 to 4, and 1
// for an external display, which is looked at from further.
func outputScale(override float64, connType, mmW, mmH uint32, w, h int) float64 {
	if override > 0 {
		return override
	}
	if !isInternal(connType) || mmW == 0 || mmH == 0 {
		return 1
	}
	dpi := math.Hypot(float64(w), float64(h)) / math.Hypot(float64(mmW), float64(mmH)) * 25.4
	return min(max(math.Round(dpi/160*4)/4, 1), 4)
}

// selection is the connector the backend draws on, and how.
type selection struct {
	connector connector
	crtc      uint32
	mode      drmModeModeInfo
	name      string
}

var (
	errNoConnector  = errors.New("no connected display")
	errNotConnected = errors.New("the connector is not connected")
)

// selectOutput picks the connector named want, or the first connected one,
// and returns the names of the card's connectors too.
func selectOutput(c card, want string) (selection, []string, error) {
	res, err := c.Resources()
	if err != nil {
		return selection{}, nil, fmt.Errorf("no display controller: %w", err)
	}
	if len(res.crtcs) == 0 || len(res.connectors) == 0 {
		return selection{}, nil, errors.New("no display controller")
	}
	var names []string
	failure := errNoConnector
	for _, id := range res.connectors {
		conn, err := c.Connector(id)
		if err != nil {
			failure = fmt.Errorf("connector %d: %w", id, err)
			continue
		}
		name := connectorName(conn.typ, conn.typeID)
		names = append(names, name)
		if want != "" && !strings.EqualFold(want, name) {
			continue
		}
		if conn.connection != connected || len(conn.modes) == 0 {
			if want != "" {
				failure = errNotConnected
			}
			continue
		}
		crtc, current, err := findCRTC(c, res, conn)
		if err != nil {
			failure = fmt.Errorf("%s: %w", name, err)
			continue
		}
		mode, _ := pickMode(conn.modes, current)
		return selection{connector: conn, crtc: crtc, mode: mode, name: name}, names, nil
	}
	return selection{}, names, failure
}

// findCRTC returns the CRTC that drives conn, or one that can, preferring an
// unused CRTC so other lit displays stay on, and the mode showing on it.
func findCRTC(c card, res resources, conn connector) (uint32, *drmModeModeInfo, error) {
	if conn.encoderID != 0 {
		if e, err := c.Encoder(conn.encoderID); err == nil && e.crtcID != 0 {
			if s, err := c.CRTC(e.crtcID); err == nil && s.modeValid {
				return e.crtcID, &s.mode, nil
			}
			return e.crtcID, nil, nil
		}
	}
	var fallback uint32
	for _, id := range conn.encoders {
		e, err := c.Encoder(id)
		if err != nil {
			continue
		}
		for i, crtc := range res.crtcs {
			if e.possibleCrtcs&(1<<i) == 0 {
				continue
			}
			if s, err := c.CRTC(crtc); err == nil && !s.modeValid {
				return crtc, nil, nil
			}
			if fallback == 0 {
				fallback = crtc
			}
		}
	}
	if fallback != 0 {
		return fallback, nil, nil
	}
	return 0, nil, errors.New("no CRTC can drive it")
}

// probeDumb reports whether a card has buffers the CPU can draw into.
func probeDumb(c card) error {
	b, err := c.CreateDumb(64, 64)
	if err != nil {
		return fmt.Errorf("no dumb buffers: %w", err)
	}
	return c.DestroyDumb(b)
}

// openOutput opens the configured card, or the first that can show the
// configured connector. needDumb skips cards the CPU cannot draw on.
func openOutput(sys system, cfg platform.LinuxDisplay, needDumb bool) (card, string, selection, error) {
	paths := []string{cfg.Device}
	if cfg.Device == "" {
		var err error
		if paths, err = sys.cards(); err != nil {
			return nil, "", selection{}, fmt.Errorf("mygo: cannot list the display devices: %w", err)
		}
	}
	if len(paths) == 0 {
		return nil, "", selection{}, errors.New("mygo: no display device in /dev/dri (is the DRM driver loaded?)")
	}
	var (
		failures        []error
		names           []string
		denied, present bool
	)
	for _, path := range paths {
		c, err := sys.openCard(path)
		if err != nil {
			denied = denied || errors.Is(err, fs.ErrPermission)
			failures = append(failures, fmt.Errorf("%s: %w", path, err))
			continue
		}
		sel, found, err := selectOutput(c, cfg.Connector)
		names = append(names, found...)
		present = present || errors.Is(err, errNotConnected)
		if err == nil && needDumb {
			err = probeDumb(c)
		}
		if err == nil {
			return c, path, sel, nil
		}
		c.Close()
		failures = append(failures, fmt.Errorf("%s: %w", path, err))
	}
	cause := errors.Join(failures...)
	switch {
	case cfg.Connector != "" && present:
		return nil, "", selection{}, fmt.Errorf("mygo: connector %s is not connected: %w", cfg.Connector, cause)
	case cfg.Connector != "" && len(names) > 0 && !slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, cfg.Connector) }):
		return nil, "", selection{}, fmt.Errorf("mygo: no connector %q (available: %s): %w", cfg.Connector, strings.Join(names, ", "), cause)
	case denied:
		return nil, "", selection{}, fmt.Errorf("mygo: cannot open the display device; add the user to the video group: %w", cause)
	}
	return nil, "", selection{}, fmt.Errorf("mygo: no display to draw on: %w", cause)
}
