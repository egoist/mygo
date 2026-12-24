//go:build windows && (amd64 || arm64)

package text

import (
	"fmt"
	"sort"
	"strings"
)

func (e *dwrite) diag() string {
	var out []string
	for k, f := range e.ascii {
		out = append(out, fmt.Sprintf("ascii %+v: lines %d checked %d disagreed %v", k, f.lines, f.checked, f.disagreed))
	}
	for k, f := range e.wrapFonts {
		out = append(out, fmt.Sprintf("wrap %+v: lines %d checked %d disagreed %v", k, f.lines, f.checked, f.disagreed))
	}
	for k, f := range e.fonts {
		m, g := e.mode(f, 1)
		out = append(out, fmt.Sprintf("font %+v: %p mode %d gridfit %d", k, f, m, g))
	}
	for k, f := range e.faces {
		out = append(out, fmt.Sprintf("face %+v: %+v", k, f))
	}
	sort.Strings(out)
	return fmt.Sprintf("params %#x text %+v clearType %v aliased %v bgr %v level %v han %v\n", e.params, e.text, e.clearType, e.aliased, e.bgr, e.clearLevel, e.han) + strings.Join(out, "\n") + "\n"
}
