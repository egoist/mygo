//go:build linux && !android

package drm

import (
	"sync"

	"github.com/egoist/mygo/internal/platform"
)

// Key and button codes of input-event-codes.h.
const (
	keyEsc        = 1
	keyLeftCtrl   = 29
	keyLeftShift  = 42
	keyRightShift = 54
	keyLeftAlt    = 56
	keyCapsLock   = 58
	keyF1         = 59
	keyF10        = 68
	keyNumLock    = 69
	keyF11        = 87
	keyF12        = 88
	keyRightCtrl  = 97
	keyRightAlt   = 100
	keyMute       = 113
	keyVolumeDown = 114
	keyVolumeUp   = 115
	keyPower      = 116
	keyLeftMeta   = 125
	keyRightMeta  = 126
	keyBack       = 158
	keyForward    = 159

	btnLeft       = 0x110
	btnRight      = 0x111
	btnMiddle     = 0x112
	btnSide       = 0x113
	btnExtra      = 0x114
	btnForward    = 0x115
	btnBack       = 0x116
	btnToolFinger = 0x145
	btnTouch      = 0x14a
)

// layoutKey is what a key does on a US QWERTY keyboard.
type layoutKey struct {
	key            platform.Key
	plain, shifted string
}

var (
	usKeysOnce sync.Once
	usKeysMap  map[uint32]layoutKey
)

func usKeys() map[uint32]layoutKey {
	usKeysOnce.Do(func() { usKeysMap = usLayout() })
	return usKeysMap
}

func usLayout() map[uint32]layoutKey {
	m := map[uint32]layoutKey{}
	add := func(code uint32, plain, shifted string) {
		m[code] = layoutKey{platform.KeyForRune([]rune(plain)[0]), plain, shifted}
	}
	for first, row := range map[uint32]string{16: "qwertyuiop", 30: "asdfghjkl", 44: "zxcvbnm"} {
		for i, r := range row {
			add(first+uint32(i), string(r), string(r-'a'+'A'))
		}
	}
	for i, r := range "1234567890" {
		add(2+uint32(i), string(r), string("!@#$%^&*()"[i]))
	}
	add(12, "-", "_")
	add(13, "=", "+")
	add(26, "[", "{")
	add(27, "]", "}")
	add(39, ";", ":")
	add(40, "'", "\"")
	add(41, "`", "~")
	add(43, "\\", "|")
	add(51, ",", "<")
	add(52, ".", ">")
	add(53, "/", "?")
	add(57, " ", " ")
	for code, k := range map[uint32]platform.Key{
		keyEsc: platform.KeyEscape, 14: platform.KeyBackspace, 15: platform.KeyTab, 28: platform.KeyEnter,
		96: platform.KeyEnter, 102: platform.KeyHome, 103: platform.KeyUp, 104: platform.KeyPageUp,
		105: platform.KeyLeft, 106: platform.KeyRight, 107: platform.KeyEnd, 108: platform.KeyDown,
		109: platform.KeyPageDown, 110: platform.KeyInsert, 111: platform.KeyDelete,
		127: platform.KeyContextMenu, 139: platform.KeyContextMenu, keyF11: platform.KeyF11, keyF12: platform.KeyF12,
		keyMute: platform.KeyMute, keyVolumeDown: platform.KeyVolumeDown, keyVolumeUp: platform.KeyVolumeUp,
		keyPower: platform.KeyPower, keyBack: platform.KeyBack, keyForward: platform.KeyForward,
	} {
		m[code] = layoutKey{key: k}
	}
	for code := uint32(keyF1); code <= keyF10; code++ {
		m[code] = layoutKey{key: platform.KeyF1 + platform.Key(code-keyF1)}
	}
	return m
}

// The number pad types its digits with Num Lock on and moves without.
var padKeys = map[uint32]struct {
	digit string
	moves platform.Key
}{
	71: {"7", platform.KeyHome}, 72: {"8", platform.KeyUp}, 73: {"9", platform.KeyPageUp},
	75: {"4", platform.KeyLeft}, 76: {"5", platform.KeyUnknown}, 77: {"6", platform.KeyRight},
	79: {"1", platform.KeyEnd}, 80: {"2", platform.KeyDown}, 81: {"3", platform.KeyPageDown},
	82: {"0", platform.KeyInsert}, 83: {".", platform.KeyDelete},
}

var padSigns = map[uint32]string{55: "*", 74: "-", 78: "+", 98: "/", 117: "="}

// translate returns the key a code presses and what it types.
func translate(code uint32, shift, capsLock, numLock bool) (platform.Key, string) {
	if p, ok := padKeys[code]; ok {
		if numLock {
			return platform.KeyForRune(rune(p.digit[0])), p.digit
		}
		return p.moves, ""
	}
	if s, ok := padSigns[code]; ok {
		return platform.KeyForRune(rune(s[0])), s
	}
	k := usKeys()[code]
	if capsLock && k.key >= platform.KeyA && k.key <= platform.KeyZ {
		shift = !shift
	}
	if shift {
		return k.key, k.shifted
	}
	return k.key, k.plain
}

// modifierOf is the modifier a code holds, 0 for other keys.
func modifierOf(code uint32) platform.Modifiers {
	switch code {
	case keyLeftShift, keyRightShift:
		return platform.ModShift
	case keyLeftCtrl, keyRightCtrl:
		return platform.ModCtrl
	case keyLeftAlt, keyRightAlt:
		return platform.ModAlt
	case keyLeftMeta, keyRightMeta:
		return platform.ModSuper
	}
	return 0
}

// terminalOf is the virtual terminal a function key switches to with Ctrl
// and Alt, 0 for other keys.
func terminalOf(code uint32) int {
	switch {
	case code >= keyF1 && code <= keyF10:
		return int(code-keyF1) + 1
	case code == keyF11 || code == keyF12:
		return int(code-keyF11) + 11
	}
	return 0
}
