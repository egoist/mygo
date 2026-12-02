//go:build mygo_host

package ui

import (
	"sync"
	"testing"

	"github.com/egoist/mygo/internal/text"
)

type rendererTestFonts struct{}

func (rendererTestFonts) Font(text.Style) text.NativeFont { return nil }
func (rendererTestFonts) Shape([]rune, text.Style, []text.Span, float32, bool, bool) []text.NativeLine {
	return nil
}
func (rendererTestFonts) Register([]byte, string) error { return nil }
func (rendererTestFonts) Families() []text.FontFamily   { return nil }

var externalRendererFontsOnce sync.Once

func prepareExternalRendererFonts(t *testing.T) {
	t.Helper()
	var err error
	externalRendererFontsOnce.Do(func() {
		err = text.UseNativeProvider(rendererTestFonts{})
	})
	if err != nil {
		t.Fatal(err)
	}
}
