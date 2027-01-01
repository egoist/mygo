package richtext

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/l10n"
	_ "github.com/egoist/mygo/locales/ja"
)

func TestHistoryIndentUsesLocaleAndSingularCount(t *testing.T) {
	bullet := ParagraphStyle{List: Bullets}
	doc := NewDocument(TextOf(Paragraph{Style: bullet, Runs: []Run{{Text: "A"}}}))
	doc.Indent(1)
	got := historyMessage(doc.undo[0], true, l10n.In("ja"))
	if !strings.Contains(got, "やり直し") || !strings.Contains(got, "レベル2") {
		t.Fatalf("Japanese redo announcement = %q", got)
	}
}
