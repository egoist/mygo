// Package text supplies the optional native font-provider extension for external hosts.
//
// This package is unstable: it tracks internal/text with no compatibility
// promise across releases.
package text

import (
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/text"
)

type (
	TextStyle             = text.Style
	TextSpan              = text.Span
	FontFamily            = text.FontFamily
	FontShade             = text.Shade
	NativeFont            = text.NativeFont
	NativeFontMetrics     = text.NativeFontMetrics
	NativeBitmap          = text.NativeBitmap
	NativeGlyph           = text.NativeGlyph
	NativeRun             = text.NativeRun
	NativeLine            = text.NativeLine
	NativeTextProvider    = text.NativeTextProvider
	NativeTextRendering   = text.NativeTextRendering
	NativeRegisteredFonts = text.NativeRegisteredFonts
	TextParams            = scene.TextParams
)

// UseFontProvider installs the host's native system font provider before any UI
// text is laid out. Built-in backends keep their default engine unless used.
func UseFontProvider(p NativeTextProvider) error { return text.UseNativeProvider(p) }
