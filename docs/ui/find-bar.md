# Find bar

<!-- preview find-bar 200 -->

`ui.FindBar` shows a bar for finding text while a `*Signal[bool]` is true,
as Safari's and Xcode's: a field of the query, which takes the focus as the
bar opens with the last query selected, how many matches there are,
previous and next buttons choosing the current match, and Done.

```go
finding, query, match := ui.NewSignal(false), ui.NewSignal(""), ui.NewSignal(0)
found := ui.NewMemoFunc(func() []int { return find(doc.Get(), query.Get()) }, nil)

bar := ui.FindBar(finding, query, func() int { return len(found.Get()) }, match)
ui.Shortcut(ui.Cmd, ui.KeyF, func() {
	finding.Set(true)
	bar.Focus()
})
```

Calling `bar.Focus()` beside `finding.Set(true)` brings the keyboard back
to the find field with the query selected when the bar is already open,
as browsers and editors do when Cmd+F is pressed again from the document.
The app finds: the function counts the matches of the query, and the bar
follows it, keeping the current match, from 0, below the count; the app
shows the current match, following its signal.

## Options and extra controls

Chain `CaseSensitive`, `WholeWord`, `Regexp`, `Invalid`, and `Extra` on the
`*ui.FindBarElement` returned by `ui.FindBar` to add search option toggles,
invalid-query feedback, or app-specific controls such as a scope picker:

```go
caseSens := ui.NewSignal(false)
wholeWord := ui.NewSignal(false)
useRegex := ui.NewSignal(false)
scope := ui.NewSignal("all")

bar := ui.FindBar(finding, query, found.Count, match).
	CaseSensitive(caseSens).
	WholeWord(wholeWord).
	Regexp(useRegex).
	Invalid(func() bool { return found.Err() != nil }).
	Extra(func() {
		ui.SelectNamed(scope, []string{"all", "body", "headers"}, func(v string) string {
			switch v {
			case "body":
				return "Body"
			case "headers":
				return "Headers"
			default:
				return "All"
			}
		}).Label("Scope")
	})
```

Each configured toggle (`Aa`, `ab`, `.*`) binds to its `*Signal[bool]`. While
`Invalid` is true, the find field is marked invalid, the status shows
"Invalid", and previous/next stepping is disabled. Controls built by `Extra`
sit between the toggles and the match count.

## Finding in texts

`ui.TextHighlight` finds and marks for you in the texts an element shows,
as a browser's find in page does: texts, rich texts, a
[Markdown view](markdown.md#finding-in-a-view), a `Selectable` document.
It marks every match of its terms, case-insensitively by default, the current
one in another color, scrolls the current match into view as it changes, and
counts the matches for the bar:

```go
finding, query, match := ui.NewSignal(false), ui.NewSignal(""), ui.NewSignal(0)
caseSens, wholeWord, useRegex := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
found := &ui.TextHighlight{
	Terms:         func() []string { return []string{query.Get()} },
	Current:       match.Get,
	CaseSensitive: caseSens.Get,
	WholeWord:     wholeWord.Get,
	Regexp: func(expr string) (ui.TextMatcher, error) {
		if !useRegex.Get() {
			return nil, nil
		}
		return regexp.Compile(expr)
	},
}
ui.FindBar(finding, query, found.Count, match).
	CaseSensitive(caseSens).
	WholeWord(wholeWord).
	Regexp(useRegex).
	Invalid(func() bool { return found.Err() != nil })
ui.Column().Children(func() {
	for _, p := range paragraphs {
		ui.Text(p)
	}
}).HighlightText(found)
```

`CaseSensitive` matches exact letter case; `WholeWord` keeps only matches on
word boundaries (for both literal terms and regular expressions). `Regexp`
compiles each non-empty term with `"(?m)"` (or `"(?mi)"` when not case
sensitive) — supplying `regexp.Compile` in the callback keeps `regexp` opt-in
for binary size. Returning `(nil, nil)` falls back to literal matching, and
returning an error records it in `found.Err()` and matches nothing.

The marks are painted under the glyphs, over the texts as they are laid
out: the texts, their runs and what Copy copies stay as they are, and the
marks follow the texts as they change. Hidden and `Unselectable` texts,
the labels of controls and the texts of text inputs are left out (text
inputs style ranges with `TextRanges`). Several terms mark a search's
keywords at once; without `Current`, no match is the current one. `Color`
and `CurrentColor` set the marks' colors, a light yellow and an orange by
default.

`TextHighlight` walks laid-out texts mounted in the element tree by design.
For virtualized [`ui.List`](list.md) bodies where off-screen rows are not
mounted, count matches in app code (passed as `FindBar`'s `matches` callback)
and highlight visible rows with `ui.Spans`, or use the
[code editor](code-editor.md).

## Keyboard

Enter in the field goes to the next match, Shift+Enter to the previous, as
do Cmd+G and Shift+Cmd+G on macOS, F3 and Shift+F3 elsewhere, round the
ends; Escape and Done close the bar.

While closed, it shows nothing. The [code editor](code-editor.md) has a
find bar of its own, which also replaces.

## Accessibility

Assistive technology sees a toolbar named "Find", holding a text field, any
configured option toggles ("Match case", "Match whole word", "Use regular
expression", each with its checked state), and hears the count of matches
("3 of 12", "No matches", "Invalid") as it changes, a status. Its names,
status and Done are in the window's language
([MyGo's own strings](../i18n.md#mygos-own-strings)).
