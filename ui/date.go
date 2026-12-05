package ui

import (
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
)

// dateLook is the look of calendars and date inputs, made as the first of them is
// (lazy).
type dateLook struct {
	calendarStyle    style.Attr
	calendarHead     style.Attr
	calendarTitle    style.Attr
	calendarArrow    style.Attr
	calendarWeek     style.Attr
	calendarWeekday  style.Attr
	calendarDayStyle style.Attr
	dateInputStyle   style.Attr
}

var dateLookOf lazy[dateLook]

func dateLooks() *dateLook {
	return dateLookOf.get(func() dateLook {
		return dateLook{
			calendarStyle:   style.Of(style.Gap(2), style.NoShrink(true), style.Radius(6)),
			calendarHead:    style.Of(style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(4), style.Padding(0, 0, 4, 0)),
			calendarTitle:   style.FontWeight(style.Bold),
			calendarArrow:   style.Of(buttonStyle.get(), style.Padding(4, 10), style.MinHeight(24)),
			calendarWeek:    style.Direction(style.Horizontal),
			calendarWeekday: style.Of(style.Width(32), style.TextAlign(style.Center), style.FontSize(11), style.TextColor(style.Palette.TextMuted)),
			calendarDayStyle: style.Of(style.Width(32), style.Height(28), style.Radius(6), style.Align(style.Center), style.Justify(style.Center),
				style.Hover(style.Background(style.Palette.SurfaceHover)),
				style.Checked(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText))),
			dateInputStyle: style.Of(buttonStyle.get(), style.Justify(style.SpaceBetween), style.AlignSelf(style.Start), style.MinWidth(130), style.Padding(5, 8, 5, 10)),
		}
	})
}

// CalendarElement is a Calendar.
type CalendarElement struct {
	Element
	cal *calendar
}

// calendar is the state of a Calendar.
type calendar struct {
	// browse says that the keys and the buttons move the cursor without
	// choosing; choose runs as a day is chosen.
	browse bool
	choose func(day time.Time)
	grid   Element
}

// Calendar returns a month's calendar choosing date's day, as SwiftUI's
// graphical date picker, in the window's language, its weeks starting on
// the first day of the user's regional formats (Context.Region): a click
// chooses a day, as the arrows do while the calendar has the focus, Page
// Up and Page Down or its buttons move by months, and Home and End go to
// the first and the last day of the month. A day chosen keeps the time of
// day and the location of date. Assistive technology reads the day under
// the keys as they move. Browse makes the keys and the buttons move
// without choosing.
//
//	due := ui.NewSignal(time.Now())
//	ui.Calendar(due).Label("Due date")
func Calendar(date *Signal[time.Time]) *CalendarElement {
	c := cur()
	cal := &calendar{}
	el := calendarView(c, date, cal)
	return &CalendarElement{Element: el, cal: cal}
}

// Browse lets the user move about the calendar without choosing a day:
// its buttons and Page Up and Page Down only show other months, and the
// arrows, Home and End only move among the days, until a click, Enter or
// Space chooses one, as in a date input's calendar. The calendar goes
// back to date's day as the app sets another.
func (cal *CalendarElement) Browse() *CalendarElement {
	cal.cal.browse = true
	return cal
}

// OnChoose runs fn with the day a click, Enter or Space chose, after it
// set the date, even when it was the day chosen already: a calendar in a
// popover closing as the user picks a day.
func (cal *CalendarElement) OnChoose(fn func(day time.Time)) *CalendarElement {
	cal.cal.choose = fn
	return cal
}

// Style sets the calendar's style, as Element.Style does.
func (cal *CalendarElement) Style(attrs ...style.Attr) *CalendarElement {
	cal.Element.Style(attrs...)
	return cal
}

// calendarView makes a calendar choosing date's day.
func calendarView(c *Context, date *Signal[time.Time], cal *calendar) Element {
	e := c.e
	f := c.formatsOf()
	// cursor is the day the keys move from.
	cursor := NewSignal(date.Peek())
	Watch(date.Get, func(d, _ time.Time) { cursor.Set(d) })
	cursorDay := NewMemo(func() int64 { return dayNumber(cursor.Get()) })
	chosenDay := NewMemo(func() int64 { return dayNumber(date.Get()) })
	atCursor, chosen := NewSelector[int64](cursorDay), NewSelector[int64](chosenDay)
	// month is the cursor's month, as year*12 + month-1.
	month := NewMemo(func() int64 {
		y, m, _ := cursor.Get().Date()
		return int64(y)*12 + int64(m-1)
	})
	firstOf := func(m int64) time.Time { return time.Date(int(m/12), time.Month(m%12+1), 1, 0, 0, 0, 0, time.UTC) }
	// start is the first day shown: the first day of the week on or before
	// the month's first.
	start := NewMemo(func() int64 {
		region, _ := f.get()
		first := firstOf(month.Get())
		return dayNumber(first) - int64((int(first.Weekday())-int(region.FirstWeekday)+7)%7)
	})
	title := NewMemo(func() string {
		_, locale := f.get()
		m := month.Get()
		return f.formatted(fmtKey{locale, fmtMonthYear, m}, func() string {
			return i18n.FormatDate(locale, firstOf(m), i18n.DateOptions{Skeleton: "yMMMM"})
		})
	})
	today := dayNumber(c.Now())

	choose := func(d time.Time) {
		next := withDay(date.Peek(), d)
		date.Set(next)
		cursor.Set(next)
		if cal.choose != nil {
			cal.choose(next)
		}
	}
	move := func(d time.Time) {
		if cal.browse {
			cursor.Set(d)
		} else {
			date.Set(withDay(date.Peek(), d))
		}
	}
	moveMonth := func(delta int) {
		// AddDate turns February 31 into March: the cursor stays in the
		// month asked for, on its last day when it has fewer days.
		cur := cursor.Peek()
		last := time.Date(cur.Year(), cur.Month()+time.Month(delta)+1, 0, 0, 0, 0, 0, time.UTC)
		move(time.Date(last.Year(), last.Month(), min(cur.Day(), last.Day()),
			cur.Hour(), cur.Minute(), cur.Second(), cur.Nanosecond(), cur.Location()))
	}

	grid := c.add(kindBox).baseStyle(dateLooks().calendarStyle).Focusable().Role(RoleTable).Label(title)
	cal.grid = grid
	grid.OnKey(func(k KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		cur := cursor.Peek()
		// Right to left, the days run from the right.
		switch e.lineKey(grid.id, k.Key) {
		case KeyLeft:
			move(cur.AddDate(0, 0, -1))
		case KeyRight:
			move(cur.AddDate(0, 0, 1))
		case KeyUp:
			move(cur.AddDate(0, 0, -7))
		case KeyDown:
			move(cur.AddDate(0, 0, 7))
		case KeyPageUp:
			moveMonth(-1)
		case KeyPageDown:
			moveMonth(1)
		case KeyHome:
			move(time.Date(cur.Year(), cur.Month(), 1, cur.Hour(), cur.Minute(), cur.Second(), cur.Nanosecond(), cur.Location()))
		case KeyEnd:
			move(time.Date(cur.Year(), cur.Month()+1, 0, cur.Hour(), cur.Minute(), cur.Second(), cur.Nanosecond(), cur.Location()))
		case KeyEnter, KeySpace:
			choose(cur)
		default:
			return false
		}
		return true
	})
	var cells [42]Element
	grid.Children(func() {
		Row().Style(dateLooks().calendarHead).Children(func() {
			monthButton(c, f, true).OnClick(func() { moveMonth(-1) })
			Text(title).Style(dateLooks().calendarTitle)
			monthButton(c, f, false).OnClick(func() { moveMonth(1) })
		})
		Row().Style(dateLooks().calendarWeek).Children(func() {
			for i := range 7 {
				Text(func() string {
					region, locale := f.get()
					return i18n.Weekdays(locale, i18n.Short, true)[(int(region.FirstWeekday)+i)%7]
				}).Style(dateLooks().calendarWeekday).Role(RoleColumnHeader)
			}
		})
		for w := range 6 {
			Row().Style(dateLooks().calendarWeek).Role(RoleRow).Children(func() {
				for d := range 7 {
					i := int64(w*7 + d)
					day := func() int64 { return start.Get() + i }
					cell := c.add(kindBox).baseStyle(dateLooks().calendarDayStyle).Role(RoleButton)
					cells[i] = cell
					cell.Label(func() string {
						n := day()
						_, locale := f.get()
						return f.formatted(fmtKey{locale, fmtDay, n}, func() string {
							return i18n.FormatDate(locale, dayOf(n), i18n.DateOptions{Skeleton: "yMMMMd"})
						})
					})
					cell.Checked(func() bool { return chosen.Is(day()) })
					cell.Style(style.Dynamic(func() style.Attr {
						n := day()
						var s [3]style.Attr
						if dayOf(n).Month() != firstOf(month.Get()).Month() {
							s[0] = style.TextColor(style.Palette.TextMuted)
						}
						if atCursor.Is(n) {
							s[1] = style.Background(style.Palette.SurfaceHover)
						}
						if n == today {
							s[2] = style.Of(style.BorderWidth(1), style.BorderColor(style.Palette.Accent))
						}
						return style.Of(s[:]...)
					}))
					cell.OnClick(func() { choose(dayOf(day())) })
					cell.Children(func() {
						Text(func() string {
							_, locale := f.get()
							return f.number(locale, dayOf(day()).Day(), 1)
						})
					})
				}
			})
		}
	})
	// Assistive technology reads the day under the keys, as the grid's
	// active descendant.
	r := e.relOf(grid.id)
	Effect(func() {
		i := cursorDay.Get() - start.Get()
		if i >= 0 && i < 42 {
			r.active = cells[i]
		}
		e.mark(grid.id, dirtyAccess)
	})
	return grid
}

// monthButton makes a calendar's button going to the month before, back,
// or after, its arrow drawn.
func monthButton(c *Context, f *formats, back bool) Element {
	b := c.add(kindBox).baseStyle(dateLooks().calendarArrow).Focusable().Role(RoleButton)
	b.Label(func() string {
		if back {
			return f.texts().PreviousMonth()
		}
		return f.texts().NextMonth()
	})
	b.Children(func() {
		Box().Style(style.Width(6), style.Height(10), style.NoShrink(true)).Draw(func(p *Painter, r Rect) {
			tip, ends := float32(0.15), float32(0.85) // ‹
			if !back {
				tip, ends = ends, tip // ›
			}
			var path Path
			path.MoveTo(r.X+r.W*ends, r.Y+r.H*0.1).LineTo(r.X+r.W*tip, r.Y+r.H*0.5).LineTo(r.X+r.W*ends, r.Y+r.H*0.9)
			p.StrokePath(&path, 1.5, style.Palette.Text)
		})
	})
	return b
}

// DateInput returns a field showing date's day in the user's regional
// formats, as 1/5/2026 in the United States, which a calendar below it
// changes. A click, Enter, Space or Down opens the calendar, where a
// click chooses a day, as do the arrows and Enter; Page Up and Page
// Down, or its buttons, move by months, and Escape closes it. A day
// chosen keeps the time of day and the location of date.
//
//	ui.Field("Due", func() { ui.DateInput(due) })
func DateInput(date *Signal[time.Time]) Element {
	c := cur()
	e := c.e
	f := c.formatsOf()
	open := NewSignal(false)
	text := NewMemo(func() string {
		_, locale := f.get()
		d := date.Get()
		return f.formatted(fmtKey{locale, fmtShortDate, dayNumber(d)}, func() string {
			return i18n.FormatDate(locale, d, i18n.DateOptions{Skeleton: "yMd"})
		})
	})
	el := c.add(kindBox).baseStyle(dateLooks().dateInputStyle).Focusable().Role(RolePopUpButton)
	id := el.id
	Effect(func() {
		v := text.Get()
		if e.n(id).flags&flagRemoved == 0 {
			e.x(id).value = v
			e.mark(id, dirtyAccess)
		}
	})
	el.Children(func() {
		Text(text).Style(style.NoWrap(true))
		Box().Style(style.Width(14), style.Height(14), style.NoShrink(true)).Draw(func(p *Painter, r Rect) {
			// A calendar's page.
			c := style.Palette.TextMuted
			p.Border(Rect{r.X + 1, r.Y + 2, r.W - 2, r.H - 3}, c, 1.2, 2)
			p.Fill(Rect{r.X + 1, r.Y + 5, r.W - 2, 1.2}, c, 0)
		})
	})
	el.OnClick(func() { open.Set(!open.Peek()) })
	el.OnKey(func(k KeyEvent) bool {
		if k.Mods == 0 && (k.Key == KeyEnter || k.Key == KeySpace || k.Key == KeyDown) {
			open.Set(true)
			return true
		}
		return false
	})
	Popover(el, open, func(panel Element) {
		cal := &calendar{browse: true, choose: func(time.Time) { open.Set(false) }}
		calendarView(c, date, cal).Focus()
	})
	return el
}
