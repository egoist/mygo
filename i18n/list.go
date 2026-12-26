package i18n

import (
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

// ListType chooses a conjunction, alternatives, or a list of already formatted units.
type ListType uint8

const (
	ListAnd ListType = iota
	ListOr
	ListUnit
)

// ListStyle chooses full, abbreviated, or minimal list punctuation and words.
type ListStyle uint8

const (
	ListLong ListStyle = iota
	ListShort
	ListNarrow
)

// ListOptions defaults to a long conjunction, as Intl.ListFormat does.
type ListOptions struct {
	Type  ListType
	Style ListStyle
}

// FormatList joins items in locale's way; invalid options panic, even for no items.
func FormatList(locale string, items []string, o ListOptions) string {
	return NewListFormatter(locale, o).Format(items)
}

// ListPart is an item or a literal in a formatted list. ItemIndex is the
// zero-based index of the original item, or -1 for a locale-supplied literal.
type ListPart struct {
	Text      string
	ItemIndex int
}

// FormatListParts formats a list as separate items and locale-supplied literals.
// Invalid options panic, even for no items.
func FormatListParts(locale string, items []string, o ListOptions) []ListPart {
	return NewListFormatter(locale, o).FormatParts(items)
}

// ListFormatter is immutable and safe for concurrent use; only its users link list data.
type ListFormatter struct {
	patterns [4]listPattern
	lang     string
}

type listPattern struct{ before, between, after string }

type listLayout struct {
	before, after string
	// The first two and last separators may differ. Only middle can repeat.
	first, second, middle, last string
}

type listFormatterKey struct {
	locale int
	o      ListOptions
}

var listFormatters struct {
	mu sync.RWMutex
	m  map[listFormatterKey]*ListFormatter
}

// NewListFormatter returns a formatter for locale and o; unknown types or styles panic.
func NewListFormatter(locale string, o ListOptions) *ListFormatter {
	if o.Type > ListUnit || o.Style > ListNarrow {
		panic("i18n: unknown list type or style")
	}
	index := keyOf(locale).data
	key := listFormatterKey{index, o}
	listFormatters.mu.RLock()
	f := listFormatters.m[key]
	listFormatters.mu.RUnlock()
	if f != nil {
		return f
	}
	lang, _, _ := strings.Cut(tables.locales[index], "-")
	f = &ListFormatter{lang: lang}
	data := listOf(index)
	base := (int(o.Type)*3 + int(o.Style)) * 4
	for i := range f.patterns {
		before, rest, _ := strings.Cut(data[base+i], "{0}")
		between, after, _ := strings.Cut(rest, "{1}")
		f.patterns[i] = listPattern{before, between, after}
	}
	listFormatters.mu.Lock()
	if listFormatters.m == nil || len(listFormatters.m) >= 512 {
		listFormatters.m = map[listFormatterKey]*ListFormatter{}
	}
	listFormatters.m[key] = f
	listFormatters.mu.Unlock()
	return f
}

// Format preserves items verbatim and in order, returning "" for no items.
func (f *ListFormatter) Format(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		p := f.ending(f.patterns[0], items[1])
		return p.before + items[0] + p.between + items[1] + p.after
	case 3:
		// Concatenate the pattern pieces directly for a short plain-text list.
		start, end := f.patterns[1], f.ending(f.patterns[3], items[2])
		return end.before + start.before + items[0] + start.between + items[1] +
			start.after + end.between + items[2] + end.after
	}
	l := f.layout(items)
	n := len(l.before) + len(l.after) + len(l.first) + len(l.second) + len(l.last) +
		(len(items)-4)*len(l.middle)
	for _, item := range items {
		n += len(item)
	}
	var b strings.Builder
	b.Grow(n)
	b.WriteString(l.before)
	b.WriteString(items[0])
	for i := 1; i < len(items); i++ {
		b.WriteString(l.separator(i, len(items)))
		b.WriteString(items[i])
	}
	b.WriteString(l.after)
	return b.String()
}

// FormatParts returns the same text as Format in parts. Each item has its own
// part, even when empty, and each intervening run of literal text has one part.
// It returns nil for no items. The caller owns the returned slice.
func (f *ListFormatter) FormatParts(items []string) []ListPart {
	switch len(items) {
	case 0:
		return nil
	case 1:
		return []ListPart{{Text: items[0], ItemIndex: 0}}
	}
	l := f.layout(items)
	parts := make([]ListPart, 0, 2*len(items)+1)
	if l.before != "" {
		parts = append(parts, ListPart{Text: l.before, ItemIndex: -1})
	}
	parts = append(parts, ListPart{Text: items[0], ItemIndex: 0})
	for i := 1; i < len(items); i++ {
		if text := l.separator(i, len(items)); text != "" {
			parts = append(parts, ListPart{Text: text, ItemIndex: -1})
		}
		parts = append(parts, ListPart{Text: items[i], ItemIndex: i})
	}
	if l.after != "" {
		parts = append(parts, ListPart{Text: l.after, ItemIndex: -1})
	}
	return parts
}

// layout flattens the nested patterns into literals before, between and after
// the items, without copying any item text.
func (f *ListFormatter) layout(items []string) listLayout {
	if len(items) == 2 {
		p := f.ending(f.patterns[0], items[1])
		return listLayout{before: p.before, first: p.between, after: p.after}
	}
	start := f.patterns[1]
	end := f.ending(f.patterns[3], items[len(items)-1])
	if len(items) == 3 {
		return listLayout{
			before: end.before + start.before,
			after:  end.after,
			first:  start.between,
			last:   start.after + end.between,
		}
	}
	middle := f.patterns[2]
	return listLayout{
		before: end.before + strings.Repeat(middle.before, len(items)-3) + start.before,
		after:  end.after,
		first:  start.between,
		second: start.after + middle.between,
		middle: middle.after + middle.between,
		last:   middle.after + end.between,
	}
}

func (l *listLayout) separator(next, count int) string {
	switch {
	case next == 1:
		return l.first
	case next == count-1:
		return l.last
	case next == 2:
		return l.second
	default:
		return l.middle
	}
}

// ICU changes only these exact pair/end patterns, including when a unit list uses one.
func (f *ListFormatter) ending(p listPattern, next string) listPattern {
	if next == "" || p.before != "" || p.after != "" {
		return p
	}
	switch f.lang {
	case "es":
		first := next[0] | 0x20
		switch p.between {
		case " y ":
			if first == 'i' || first == 'h' && len(next) > 1 && next[1]|0x20 == 'i' &&
				(len(next) == 2 || next[2]|0x20 != 'a' && next[2]|0x20 != 'e') {
				p.between = " e "
			}
		case " o ":
			if first == 'o' || next[0] == '8' || first == 'h' && len(next) > 1 && next[1]|0x20 == 'o' ||
				strings.HasPrefix(next, "11") && (len(next) == 2 || next[2] == ' ') {
				p.between = " u "
			}
		}
	case "he":
		if p.between == " ו" {
			r, _ := utf8.DecodeRuneInString(next)
			if !unicode.Is(unicode.Hebrew, r) {
				p.between = " ו-"
			}
		}
	}
	return p
}

type listLocale [listSlotCount]string

var listTables struct {
	once            sync.Once
	starts, records string
}

var listLocales [fmtLocaleCount]atomic.Pointer[listLocale]

func listOf(index int) *listLocale {
	if l := listLocales[index].Load(); l != nil {
		return l
	}
	listTables.once.Do(func() {
		t := unpack(fmtPackedList, packedListStartsLen, packedListRecordsLen)
		listTables.starts, listTables.records = t[0], t[1]
	})
	l := new(listLocale)
	fillRecords(index, listTables.starts, listTables.records, 0, l[:])
	if !listLocales[index].CompareAndSwap(nil, l) {
		return listLocales[index].Load()
	}
	return l
}
