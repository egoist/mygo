# Time input

<!-- preview time-input 120 -->

`ui.TimeInput` returns a field of the time of day of a `*Signal[time.Time]`,
in the hour cycle of the user's regional formats (`Context.Region`): 15:04,
or 3:04 PM, whose hours, minutes and half of the day each take the keyboard
focus, as the segments of AppKit's date picker: Up and Down step the one
with the focus round the clock, past the times the clocks skip as they go
forward, digits typed set it, going on to the minutes once the hours are
typed, the first letter of AM or PM (or of the language's names of them)
chooses the half of the day, and Left and Right move between them. The
names of the halves of the day and their place are the window's
language's: 下午3:04 in Chinese, with the half first. A time set keeps the
date and the location of the value.

```go
alarm := ui.NewSignal(time.Date(2026, 10, 15, 7, 30, 0, 0, time.Local))
ui.TimeInput(alarm).Label("Alarm")
```

A click on the hours or the minutes gives them the focus. On a touch
screen, a tap on them shows the on-screen keyboard's digits to type them
with, and a tap on the half of the day switches it, as UIKit's compact
date picker has it. In a
[field](form.md), the field's label names the whole input. With a
[date input](date-input.md), the two edit one `time.Time`.

## Styling the parts

`ui.TimeInputWith` accepts styles for the segments and for the separator
between hours and minutes. Use `s.Focused` inside `SegmentStyle` for the
focused segment and `.Style` on the returned element for the field around
those parts.

```go
ui.TimeInputWith(alarm, ui.TimeInputOptions{
    SegmentStyle: s.Of(
        s.Padding(2, 6),
        s.Focused(s.Background(s.RGB(219, 234, 254)), s.TextColor(s.RGB(23, 37, 84))),
    ),
    SeparatorStyle: s.Padding(0, 4),
}).Label("Alarm").Style(s.Padding(8, 12))
```

The segment style applies to the day period wherever the locale places it.

## Accessibility

Assistive technology sees steppers, named after the input's label and
"hours", "minutes" and "AM/PM", in the window's language, which it steps
as Up and Down do.
