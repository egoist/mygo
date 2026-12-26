//go:build linux && !android && (amd64 || arm64 || loong64)

package text

import "fmt"

// resetPlatformFonts has fontconfig load its configuration again from the
// environment, as a new process would: it is the process-wide cache that
// Pango's font maps find fonts through. It also forgets the app's fonts in
// it, which new configurations do not hold; each engine registers its own
// again (pangoEngine.reloadFontConfig).
func resetPlatformFonts() error {
	if err := pangoLoaded(); err != nil {
		// No Pango: no text stack, and no fontconfig of ours, to reset.
		fontConfigGen.Add(1)
		return nil
	}
	l := &pangoLib
	if l.fcConfigCreate == nil || l.fcConfigParseAndLoad == nil || l.fcConfigBuildFonts == nil || l.fcConfigSetCurrent == nil {
		// No fontconfig: no process-wide configuration to read again.
		fontConfigGen.Add(1)
		return nil
	}
	config := l.fcConfigCreate()
	if config == 0 {
		return fmt.Errorf("mygo: cannot create fontconfig's configuration")
	}
	ok := l.fcConfigParseAndLoad(config, 0, int32(gTrue)) != 0 && l.fcConfigBuildFonts(config) != 0
	if !ok {
		if l.fcConfigDestroy != nil {
			l.fcConfigDestroy(config)
		}
		return fmt.Errorf("mygo: cannot load fontconfig's configuration")
	}
	if l.fcConfigSetCurrent(config) == 0 {
		if l.fcConfigDestroy != nil {
			l.fcConfigDestroy(config)
		}
		return fmt.Errorf("mygo: cannot set fontconfig's configuration")
	}
	// FcConfigSetCurrent keeps a reference of its own.
	if l.fcConfigDestroy != nil {
		l.fcConfigDestroy(config)
	}
	fcAppFonts.mu.Lock()
	fcAppFonts.files, fcAppFonts.given, fcAppFonts.ownOf = nil, nil, nil
	fcAppFonts.mu.Unlock()
	fontConfigGen.Add(1)
	return nil
}
