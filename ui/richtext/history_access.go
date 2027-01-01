package richtext

import (
	"fmt"
	"iter"
	"strings"

	"github.com/egoist/mygo/internal/l10n"
)

func historyRunsEqual(a, b Text, start, end int) bool {
	next, stop := iter.Pull2(b.Runs(start, end))
	defer stop()
	for offset, run := range a.Runs(start, end) {
		otherOffset, other, ok := next()
		if !ok || offset != otherOffset || run != other {
			return false
		}
	}
	_, _, ok := next()
	return !ok
}

func historyMessage(step undoStep, redo bool, msgs l10n.Messages) string {
	direction := "undo"
	from, to := step.after, step.before
	fromEnd, toEnd := step.newEnd, step.oldEnd
	if redo {
		direction = "redo"
		from, to = step.before, step.after
		fromEnd, toEnd = step.oldEnd, step.newEnd
	}
	fallback := msgs.HistoryChange(direction, "complex", "")
	if step.name != "" {
		fallback = msgs.HistoryChange(direction, "named", step.name)
	}
	if step.start < 0 || step.start > fromEnd || step.start > toEnd ||
		fromEnd > from.Len() || toEnd > to.Len() {
		return fallback
	}
	if from.text == to.text {
		first, last := from.paragraphSpan(step.start, fromEnd)
		if len(step.parts) == 1 && historyRunsEqual(from, to, step.start, fromEnd) {
			if first == last {
				oldStyle := seqAt(from.seq(), first).style
				newStyle := seqAt(to.seq(), first).style
				oldChecked, newChecked := oldStyle.Checked, newStyle.Checked
				oldStyle.Checked, newStyle.Checked = false, false
				if oldStyle == newStyle && oldStyle.List == Tasks && oldChecked != newChecked {
					change := "unchecked"
					if newChecked {
						change = "checked"
					}
					return msgs.HistoryChange(direction, change, "")
				}
			}
			count, change, level := 0, 0, 0
			for i := first; i <= last; i++ {
				oldStyle := seqAt(from.seq(), i).style
				newStyle := seqAt(to.seq(), i).style
				delta := newStyle.Indent - oldStyle.Indent
				newLevel := newStyle.Indent + 1
				oldStyle.Indent, newStyle.Indent = 0, 0
				if oldStyle != newStyle || oldStyle.List == NoList || delta < -1 || delta > 1 {
					return fallback
				}
				if delta != 0 {
					if change != 0 && change != delta {
						return fallback
					}
					count++
					change, level = delta, newLevel
				}
			}
			if count > 0 {
				verb := "indent"
				if change < 0 {
					verb = "outdent"
				}
				return msgs.HistoryIndent(direction, verb, count, level)
			}
		}
		return fallback
	}
	removed, inserted := fromEnd-step.start, toEnd-step.start
	if len(step.parts) != 1 && removed > 0 && inserted > 0 {
		return fallback
	}
	describe := func(text Text, end int) string {
		count := end - step.start
		if count > 80 {
			return msgs.HistoryCharacters(count)
		}
		value := text.Slice(step.start, end).String()
		switch value {
		case "\n", "\u2028":
			return msgs.HistoryLineBreak()
		case "\t":
			return msgs.HistoryTab()
		case " ":
			return msgs.HistorySpace()
		}
		if strings.TrimSpace(value) == "" {
			return msgs.HistoryWhitespace(count)
		}
		return fmt.Sprintf("%q", value)
	}
	switch {
	case removed > 0 && inserted == 0:
		return msgs.HistoryChange(direction, "removed", describe(from, fromEnd))
	case inserted > 0 && removed == 0:
		verb := "inserted"
		if !redo {
			verb = "restored"
		}
		return msgs.HistoryChange(direction, verb, describe(to, toEnd))
	case removed > 0 && inserted > 0:
		return msgs.HistoryReplace(direction, describe(from, fromEnd), describe(to, toEnd))
	default:
		return fallback
	}
}
