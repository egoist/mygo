//go:build !js && !mygo_noinspector

package mygo

import (
	"os"

	"github.com/egoist/mygo/internal/tsxgen"
)

func isGeneratingTSX() bool {
	return os.Getenv("MYGO_TSX_GENERATE") != ""
}

// maybeGenerateTSX writes TSX TypeScript declarations when MYGO_TSX_GENERATE is
// set (during `mygo generate` and `mygo dev`). Compiled out of production
// builds (-tags mygo_noinspector).
func maybeGenerateTSX() (bool, error) {
	if out := os.Getenv("MYGO_TSX_GENERATE"); out != "" {
		return true, tsxgen.Write(out)
	}
	return false, nil
}
