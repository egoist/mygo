package text

import (
	"bytes"
	"strings"
	"sync"
)

// hostFonts are the fonts registered with a host whose registry is the
// process's, not an engine's, as Android's: each System New makes
// replays the app's fonts in its engine (takeAppFonts), which would
// otherwise have the host read each again, and keep each copy (#3361).
type hostFonts struct {
	mu    sync.Mutex
	fonts []hostFont
}

type hostFont struct {
	data   []byte
	family string // as registered: empty has the host name it
	name   string // the family the host gave it
}

// register has add register data under family with the host once, and
// returns the family the host gave it then. A font add failed to
// register is tried again the next time.
func (h *hostFonts) register(data []byte, family string, add func([]byte, string) (string, error)) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, f := range h.fonts {
		if f.family == family && bytes.Equal(f.data, data) {
			return f.name, nil
		}
	}
	name, err := add(data, family)
	if err != nil {
		return "", err
	}
	h.fonts = append(h.fonts, hostFont{data, family, name})
	return name, nil
}

// unregister removes fonts matching family from the cached list and has
// remove drop them from the host when any matched.
func (h *hostFonts) unregister(family string, remove func(string) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	removed := false
	n := 0
	for _, f := range h.fonts {
		if strings.EqualFold(f.name, family) || (f.family != "" && strings.EqualFold(f.family, family)) {
			removed = true
			continue
		}
		h.fonts[n] = f
		n++
	}
	clear(h.fonts[n:])
	h.fonts = h.fonts[:n]
	if !removed {
		return nil
	}
	return remove(family)
}
