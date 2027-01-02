package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

// keyboardComposer lays out a chat's composer at the bottom, as on a phone
// whose keyboard covers kb DIPs of it while a text input has the focus.
func keyboardComposer(t *testing.T, onSend func()) (*Tester, *Signal[bool]) {
	t.Helper()
	val := NewSignal("draft")
	focused := NewSignal(false)
	tt := NewTester(func() {
		Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Box().Style(style.Grow(1))
			Row().Style(style.Width(style.Fill), style.Padding(8), style.Gap(8), style.NoShrink(true)).Children(func() {
				TextArea(val).Label("Message").OnFocus(func(f bool) { focused.Set(f) }).Style(style.Grow(1), style.MinWidth(0), style.Height(40))
				Button("Send").OnClick(onSend).Style(style.Width(64), style.Height(40))
			})
		})
	}, 320, 480)
	return tt, focused
}

// keyboardFollows has the tester's window do what a phone's does as its
// keyboard shows and hides with the text input's focus: the bottom inset
// grows and shrinks by the keyboard's height.
func keyboardFollows(tt *Tester) {
	if tt.h.input.Active {
		tt.SetInsets(0, 0, 300, 0)
	} else {
		tt.SetInsets(0, 0, 0, 0)
	}
}

// A finger tapping a button while the keyboard is up clicks it: the focus
// leaves the text input, hiding the keyboard and moving what was above it,
// only as the finger lifts (#4148).
func TestTouchTapButtonWithKeyboardClicks(t *testing.T) {
	sent := 0
	tt, focused := keyboardComposer(t, func() { sent++ })
	defer tt.Close()

	r, _ := tt.Find("Message")
	tt.FingerDown(r.Center())
	tt.FingerUp(r.Center())
	if !focused.Peek() || !tt.h.input.Active {
		t.Fatalf("message did not focus on tap: focused=%v active=%v", focused.Peek(), tt.h.input.Active)
	}
	keyboardFollows(tt)

	send, _ := tt.Find("Send")
	tt.FingerDown(send.Center())
	if !tt.h.input.Active {
		t.Errorf("the keyboard hid as the finger went down on Send")
	}
	keyboardFollows(tt)
	tt.FingerUp(send.Center())
	if sent != 1 {
		t.Fatalf("Send clicked %d times, want 1", sent)
	}
	if focused.Peek() || tt.h.input.Active {
		t.Fatalf("the focus stayed in the message after the tap: focused=%v active=%v", focused.Peek(), tt.h.input.Active)
	}
}

// A finger that pans, from a button or from nothing, or is taken by the
// system, clicks nothing and leaves the focus in the text input.
func TestTouchCanceledPressKeepsTextFocus(t *testing.T) {
	for _, name := range []string{"pan", "pan from nothing", "cancel"} {
		t.Run(name, func(t *testing.T) {
			sent := 0
			tt, focused := keyboardComposer(t, func() { sent++ })
			defer tt.Close()

			r, _ := tt.Find("Message")
			tt.FingerDown(r.Center())
			tt.FingerUp(r.Center())
			keyboardFollows(tt)

			send, _ := tt.Find("Send")
			if name == "pan from nothing" {
				send = Rect{X: 150, Y: 30, W: 20, H: 20}
			}
			tt.FingerDown(send.Center())
			if name != "cancel" {
				p := send.Center()
				p.X -= 60
				tt.FingerMove(p)
				tt.FingerUp(p)
			} else {
				tt.FingerCancel()
			}
			if sent != 0 {
				t.Fatalf("Send clicked %d times, want 0", sent)
			}
			if !focused.Peek() || !tt.h.input.Active {
				t.Fatalf("the message lost the focus: focused=%v active=%v", focused.Peek(), tt.h.input.Active)
			}
		})
	}
}

// A tap on nothing still takes the focus from the text input, as it
// lifts.
func TestTouchTapNothingBlursAsItLifts(t *testing.T) {
	tt, focused := keyboardComposer(t, func() {})
	defer tt.Close()

	r, _ := tt.Find("Message")
	tt.FingerDown(r.Center())
	tt.FingerUp(r.Center())
	keyboardFollows(tt)

	tt.FingerDown(Point{160, 40})
	if !tt.h.input.Active {
		t.Errorf("the keyboard hid as the finger went down")
	}
	tt.FingerUp(Point{160, 40})
	if focused.Peek() || tt.h.input.Active {
		t.Fatalf("a tap on nothing kept the focus: focused=%v active=%v", focused.Peek(), tt.h.input.Active)
	}
}

// The mouse still moves the focus as it goes down, as on desktops.
func TestMousePressMovesFocusAsItGoesDown(t *testing.T) {
	tt, focused := keyboardComposer(t, func() {})
	defer tt.Close()
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	send, _ := tt.Find("Send")
	tt.PressButton(send.Center(), 0, 1)
	if focused.Peek() {
		t.Fatal("the mouse's press left the focus in the message")
	}
}

func TestTouchTapBlursBeforeOnClick(t *testing.T) {
	for _, name := range []string{"mouse", "finger"} {
		t.Run(name, func(t *testing.T) {
			var order []string
			var saved, sent string
			val := NewSignal("")
			tt := NewTester(func() {
				TextInput(val).Label("Name").OnFocus(func(in bool) {
					if !in {
						order = append(order, "OnFocus(false)")
						saved = val.Peek()
					}
				})
				Button("Save").OnFocus(func(in bool) {
					if in {
						order = append(order, "OnFocus(true)")
					}
				}).OnClick(func() {
					order = append(order, "OnClick")
					sent = val.Peek()
					val.Set("")
				})
			}, 300, 200)
			defer tt.Close()

			if err := tt.Click("Name"); err != nil {
				t.Fatal(err)
			}
			tt.Type("yo")
			save, _ := tt.Find("Save")
			if name == "finger" {
				tt.FingerDown(save.Center())
				tt.FingerUp(save.Center())
			} else {
				tt.PressButton(save.Center(), 0, 1)
				tt.ReleaseButton(save.Center(), 0)
			}
			if len(order) != 3 || order[0] != "OnFocus(false)" || order[1] != "OnFocus(true)" || order[2] != "OnClick" {
				t.Fatalf("%s ran %v, want [OnFocus(false) OnFocus(true) OnClick]", name, order)
			}
			if saved != "yo" || sent != "yo" || val.Peek() != "" {
				t.Fatalf("saved=%q sent=%q left=%q, want saved and sent %q and field left empty", saved, sent, val.Peek(), "yo")
			}
		})
	}
}

// A finger tapping a button while an on-screen keyboard is composing a word
// commits that word before the button's OnClick runs, while still keeping the
// keyboard up until the finger lifts and moving the focus out of the input
// before the click, as a mouse's click does (#4427, #4629).
func TestTouchTapButtonCommitsCompositionBeforeClick(t *testing.T) {
	for _, tc := range []struct {
		name   string
		area   bool
		client bool
		clear  bool
	}{
		{name: "input/events"},
		{name: "area/events", area: true},
		{name: "input/client", client: true},
		{name: "area/client", area: true, client: true},
		{name: "input/clear-on-click", clear: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			val := NewSignal("")
			focused := NewSignal(false)
			var sent, blurred string
			changes := 0
			tt := NewTester(func() {
				Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					Box().Style(style.Grow(1))
					Row().Style(style.Width(style.Fill), style.Padding(8), style.Gap(8), style.NoShrink(true)).Children(func() {
						onFocus := func(f bool) {
							focused.Set(f)
							if !f {
								blurred = val.Peek()
							}
						}
						if tc.area {
							TextArea(val).Label("Message").OnChange(func() { changes++ }).OnFocus(onFocus).
								Style(style.Grow(1), style.MinWidth(0), style.Height(40))
						} else {
							TextInput(val).Label("Message").OnChange(func() { changes++ }).OnFocus(onFocus).
								Style(style.Grow(1), style.MinWidth(0), style.Height(40))
						}
						Button("Send").OnClick(func() {
							sent = val.Peek()
							if tc.clear {
								val.Set("")
							}
						}).Style(style.Width(64), style.Height(40))
					})
				})
			}, 320, 480)
			defer tt.Close()

			r, _ := tt.Find("Message")
			tt.FingerDown(r.Center())
			tt.FingerUp(r.Center())
			keyboardFollows(tt)

			tt.Type("hello ")
			if tc.client {
				c := tt.TextInputState().Client
				c.SetMarkedText(nil, "world", TextInputRange{Start: 5, End: 5})
			} else {
				tt.Compose("world", 5)
			}
			tt.Frame()
			wasChanges := changes

			send, _ := tt.Find("Send")
			tt.FingerDown(send.Center())
			if !tt.h.input.Active {
				t.Errorf("the keyboard hid as the finger went down on Send")
			}
			if val.Peek() != "hello " {
				t.Errorf("composition committed on finger down: value %q, want %q", val.Peek(), "hello ")
			}
			keyboardFollows(tt)
			tt.FingerUp(send.Center())
			tt.Frame()

			if sent != "hello world" {
				t.Fatalf("OnClick saw %q, field now %q; want %q", sent, val.Peek(), "hello world")
			}
			if changes != wasChanges+1 {
				t.Fatalf("OnChange ran %d times on commit, want 1", changes-wasChanges)
			}
			if focused.Peek() || tt.h.input.Active {
				t.Fatalf("focus stayed in message after tap: focused=%v active=%v", focused.Peek(), tt.h.input.Active)
			}
			if tc.clear {
				if val.Peek() != "" || blurred != "hello world" {
					t.Fatalf("after clearing in OnClick: value=%q blurred=%q, want %q and %q", val.Peek(), blurred, "", "hello world")
				}
				return
			}
			if val.Peek() != "hello world" || blurred != "hello world" {
				t.Fatalf("value=%q blurred=%q, want both %q", val.Peek(), blurred, "hello world")
			}
			if ed := editOf(t, tt, "Message"); ed.composing != "" {
				t.Fatalf("composition remained %q after tap", ed.composing)
			}
			// Undo takes back the committed composition as one step.
			tt.Focus("Message")
			tt.Command("undo")
			if val.Peek() != "hello " {
				t.Fatalf("one undo after commit left %q, want %q", val.Peek(), "hello ")
			}
			tt.Command("redo")
			tt.Type("!")
			tt.Command("undo")
			if val.Peek() != "hello world" {
				t.Fatalf("undo of text typed after commit left %q, want %q", val.Peek(), "hello world")
			}
		})
	}
}

// A finger that pans or is canceled leaves both focus and the active
// composition intact.
func TestTouchCanceledPressKeepsComposition(t *testing.T) {
	for _, name := range []string{"pan", "pan from nothing", "cancel"} {
		t.Run(name, func(t *testing.T) {
			val := NewSignal("")
			sent := 0
			tt := NewTester(func() {
				Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					Box().Style(style.Grow(1))
					Row().Style(style.Width(style.Fill), style.Padding(8), style.Gap(8), style.NoShrink(true)).Children(func() {
						TextInput(val).Label("Message").Style(style.Grow(1), style.MinWidth(0), style.Height(40))
						Button("Send").OnClick(func() { sent++ }).Style(style.Width(64), style.Height(40))
					})
				})
			}, 320, 480)
			defer tt.Close()

			r, _ := tt.Find("Message")
			tt.FingerDown(r.Center())
			tt.FingerUp(r.Center())
			keyboardFollows(tt)
			tt.Type("hello ")
			tt.Compose("world", 5)

			send, _ := tt.Find("Send")
			if name == "pan from nothing" {
				send = Rect{X: 150, Y: 30, W: 20, H: 20}
			}
			tt.FingerDown(send.Center())
			if name != "cancel" {
				p := send.Center()
				p.X -= 60
				tt.FingerMove(p)
				tt.FingerUp(p)
			} else {
				tt.FingerCancel()
			}
			if sent != 0 {
				t.Fatalf("Send clicked %d times, want 0", sent)
			}
			if ed := editOf(t, tt, "Message"); ed.composing != "world" || val.Peek() != "hello " {
				t.Fatalf("canceled press altered composition: composing=%q value=%q", ed.composing, val.Peek())
			}
		})
	}
}

// A quick tap on a button inside a scroll container (pressDelay / was.waiting)
// also commits composition before OnClick runs.
func TestTouchTapButtonInScrollerCommitsComposition(t *testing.T) {
	val := NewSignal("")
	var sent string
	tt := NewTester(func() {
		Column().Style(style.Width(style.Fill), style.Height(200), style.Overflow(style.Scroll)).Children(func() {
			TextInput(val).Label("Message").Style(style.Width(200), style.Height(40))
			Button("Send").OnClick(func() { sent = val.Peek() }).Style(style.Width(100), style.Height(40))
			Box().Style(style.Height(400))
		})
	}, 300, 200)
	defer tt.Close()

	r, _ := tt.Find("Message")
	tt.FingerDown(r.Center())
	tt.FingerUp(r.Center())
	tt.Type("hello ")
	tt.Compose("world", 5)

	send, _ := tt.Find("Send")
	tt.FingerDown(send.Center())
	tt.FingerUp(send.Center())
	tt.Frame()
	if sent != "hello world" || val.Peek() != "hello world" {
		t.Fatalf("sent=%q value=%q, want both %q", sent, val.Peek(), "hello world")
	}
}

// A finger tapping a button while a custom TextInputClient has marked text
// unmarks it before OnClick runs.
func TestTouchTapButtonUnmarksTextInputClientBeforeClick(t *testing.T) {
	cl := &primitiveClient{text: "hello ", selection: TextInputSelection{Range: TextInputRange{Start: 6, End: 6}}}
	var sent string
	var unmarkedAtClick int
	tt := NewTester(func() {
		Column().Style(style.Gap(8)).Children(func() {
			Box().Label("Editor").TextInputClient(cl).Style(style.Width(200), style.Height(40))
			Button("Send").OnClick(func() {
				sent = cl.text
				unmarkedAtClick = cl.unmarks
			}).Style(style.Width(100), style.Height(40))
		})
	}, 300, 200)
	defer tt.Close()

	r, _ := tt.Find("Editor")
	tt.FingerDown(r.Center())
	tt.FingerUp(r.Center())
	c := tt.TextInputState().Client
	c.SetMarkedText(nil, "world", TextInputRange{Start: 5, End: 5})

	send, _ := tt.Find("Send")
	tt.FingerDown(send.Center())
	if cl.unmarks != 0 {
		t.Fatalf("client unmarked on finger down")
	}
	tt.FingerUp(send.Center())
	tt.Frame()
	if sent != "hello world" || unmarkedAtClick != 1 || cl.unmarks != 1 {
		t.Fatalf("sent=%q unmarkedAtClick=%d totalUnmarks=%d; want %q, 1, 1", sent, unmarkedAtClick, cl.unmarks, "hello world")
	}
}

// A finger tapping a button whose OnClick removes it, hides it, disables it,
// makes it inert or invisible, or starts its exit transition still takes the
// focus out of the text input, hides the keyboard, and does not open the
// edit menu over the input (#4633).
func TestTouchTapButtonGoneOnClickBlursTextInput(t *testing.T) {
	exitFade := &Transition{Animation: Animation{Duration: 200 * time.Millisecond, Ease: Linear}}
	for _, tc := range []struct {
		name     string
		inScroll bool
		stay     bool
	}{
		{name: "stays", stay: true},
		{name: "removed"},
		{name: "removed-in-scroller", inScroll: true},
		{name: "disabled"},
		{name: "hidden"},
		{name: "invisible"},
		{name: "inert"},
		{name: "exiting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := NewSignal("")
			shown := NewSignal(true)
			disabled := NewSignal(false)
			hidden := NewSignal(false)
			invisible := NewSignal(false)
			inert := NewSignal(false)
			var c *Context
			var btn Element
			tt := NewTester(func() {
				c = Current()
				body := func() {
					TextInput(text).Label("Search").Style(style.Width(200), style.Height(40))
					Show(shown.Get, func() {
						st := style.Dynamic(func() style.Attr {
							if tc.name == "invisible" {
								return style.Invisible(invisible.Get())
							}
							return style.Attr{}
						})
						if tc.name == "exiting" {
							st = style.Of(st, style.Exit(style.Opacity(0)), Animate(exitFade))
						}
						btn = Button("suggestion").
							Disabled(disabled.Get).
							Hidden(hidden.Get).
							IgnoreInput(inert.Get).
							Style(st).
							OnClick(func() {
								text.Set("suggestion")
								switch tc.name {
								case "removed", "removed-in-scroller", "exiting":
									shown.Set(false)
								case "disabled":
									disabled.Set(true)
								case "hidden":
									hidden.Set(true)
								case "invisible":
									invisible.Set(true)
								case "inert":
									inert.Set(true)
								}
							})
					})
					if tc.inScroll {
						Box().Style(style.Height(400))
					}
				}
				if tc.inScroll {
					Column().Style(style.Width(style.Fill), style.Height(200), style.Overflow(style.Scroll)).Children(body)
				} else {
					body()
				}
			}, 300, 200)
			t.Cleanup(tt.Close)

			tap := func(label string) {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("no %q", label)
				}
				tt.FingerDown(r.Center())
				tt.FingerUp(r.Center())
				tt.Frame()
			}
			tap("Search")
			if !c.FocusTakesText() || !tt.h.input.Active {
				t.Fatalf("the input has no focus: takesText=%v active=%v", c.FocusTakesText(), tt.h.input.Active)
			}
			tap("suggestion")
			if text.Peek() != "suggestion" {
				t.Fatalf("OnClick did not run: text=%q", text.Peek())
			}
			if menu, _ := tt.EditMenu(); c.FocusTakesText() || tt.h.input.Active || len(menu) != 0 {
				t.Fatalf("input still focused: takesText=%v active=%v editMenu=%q", c.FocusTakesText(), tt.h.input.Active, menu)
			}
			if tc.stay {
				if tt.e.focused != btn.id {
					t.Fatalf("expected focus on button %d, got %d", btn.id, tt.e.focused)
				}
			} else if tt.e.focused != 0 {
				t.Fatalf("expected focus cleared to 0, got %d", tt.e.focused)
			}
		})
	}
}

// If a button removed by its OnClick explicitly moves focus to another element,
// lifting the finger keeps focus there instead of clearing it.
func TestTouchTapRemovedButtonRespectsClickFocus(t *testing.T) {
	text, other, shown := NewSignal(""), NewSignal(""), NewSignal(true)
	var otherInput Element
	tt := NewTester(func() {
		TextInput(text).Label("Search")
		otherInput = TextInput(other).Label("Next")
		Show(shown.Get, func() {
			Button("suggestion").OnClick(func() {
				shown.Set(false)
				otherInput.Focus()
			})
		})
	}, 300, 200)
	t.Cleanup(tt.Close)

	r, _ := tt.Find("Search")
	tt.FingerDown(r.Center())
	tt.FingerUp(r.Center())
	tt.Frame()

	s, _ := tt.Find("suggestion")
	tt.FingerDown(s.Center())
	tt.FingerUp(s.Center())
	tt.Frame()

	if tt.e.focused != otherInput.id {
		t.Fatalf("expected focus on Next (%d), got %d", otherInput.id, tt.e.focused)
	}
}

// A button removed (and its node slot recycled) while a finger is down does
// not focus the unrelated node that reused its ID when the finger lifts, and
// still blurs the text input.
func TestTouchTapButtonRecycledBeforeLiftBlursTextInput(t *testing.T) {
	text := NewSignal("")
	stage := NewSignal(0)
	var replacement Element
	tt := NewTester(func() {
		TextInput(text).Label("Search")
		Show(func() bool { return stage.Get() == 0 }, func() {
			Button("old").OnClick(func() {})
		})
		Show(func() bool { return stage.Get() == 1 }, func() {
			replacement = Button("new").OnClick(func() {})
		})
	}, 300, 200)
	t.Cleanup(tt.Close)

	r, _ := tt.Find("Search")
	tt.FingerDown(r.Center())
	tt.FingerUp(r.Center())
	tt.Frame()

	oldBtn, _ := tt.Find("old")
	tt.FingerDown(oldBtn.Center())
	// Remove old button and run a frame so its node slot is recycled, then mount a new one.
	stage.Set(2)
	tt.Frame()
	stage.Set(1)
	tt.Frame()
	tt.FingerUp(oldBtn.Center())
	tt.Frame()

	if tt.e.focused != 0 || tt.h.input.Active {
		t.Fatalf("expected focus cleared (0, inactive), got focused=%d (replacement=%d) active=%v", tt.e.focused, replacement.id, tt.h.input.Active)
	}
}

// Panning starting on a TextInput, TextArea, or TextInputClient inside a
// ScrollView must not focus the input or activate the soft keyboard, whether
// the finger moves immediately or rests past pressDelay before scrolling.
// Tapping (quick or held under longPressDelay) and long-pressing still work
// as expected (#5163).
func TestTouchPanOnTextInputInScrollViewDoesNotFocus(t *testing.T) {
	for _, kind := range []string{"TextInput", "TextArea", "TextInputClient", "TextInputClient+OnPointer"} {
		for _, rest := range []time.Duration{0, pressDelay + 50*time.Millisecond} {
			name := kind + "/immediate"
			if rest > 0 {
				name = kind + "/after-pressDelay"
			}
			t.Run(name, func(t *testing.T) {
				val := NewSignal("hello world")
				cl := &primitiveClient{text: "hello world"}
				focused := false
				presses := 0
				scroll := NewScrollState()
				tt := NewTester(func() {
					ScrollView().TrackScroll(scroll).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
						Column().Style(style.Width(style.Fill), style.Padding(12), style.Gap(12)).Children(func() {
							onFocus := func(f bool) { focused = f }
							switch kind {
							case "TextInput":
								TextInput(val).Label("Field").OnFocus(onFocus).Style(style.Width(style.Fill), style.Height(44), style.NoShrink(true))
							case "TextArea":
								TextArea(val).Label("Field").OnFocus(onFocus).Style(style.Width(style.Fill), style.Height(80), style.NoShrink(true))
							case "TextInputClient":
								Box().Label("Field").TextInputClient(cl).OnFocus(onFocus).Style(style.Width(style.Fill), style.Height(44), style.NoShrink(true))
							case "TextInputClient+OnPointer":
								Box().Label("Field").TextInputClient(cl).OnFocus(onFocus).OnPointer(func(ev PointerEvent) {
									if ev.Kind == PointerPress {
										presses++
									}
								}).Style(style.Width(style.Fill), style.Height(44), style.NoShrink(true))
							}
							Box().Style(style.Height(800), style.NoShrink(true))
						})
					})
				}, 320, 300)
				t.Cleanup(tt.Close)

				r, ok := tt.Find("Field")
				if !ok {
					t.Fatal("Field not found")
				}
				start := r.Center()
				tt.FingerDown(start)
				if rest > 0 {
					tt.Advance(rest)
				}
				if focused || tt.h.input.Active || presses != 0 {
					t.Fatalf("input focused before finger lifted or moved (rest=%v): focused=%v active=%v presses=%d", rest, focused, tt.h.input.Active, presses)
				}
				for i := float32(1); i <= 6; i++ {
					tt.Advance(16 * time.Millisecond)
					tt.FingerMove(Point{start.X, start.Y - i*20})
				}
				tt.Advance(time.Second) // stop before lift so no fling stays running
				tt.FingerUp(Point{start.X, start.Y - 120})
				tt.Frame()

				if scroll.Y() <= 0 {
					t.Fatalf("ScrollView did not scroll: scrollY=%v", scroll.Y())
				}
				if focused || tt.h.input.Active || presses != 0 {
					t.Fatalf("panning focused the input: focused=%v active=%v presses=%d", focused, tt.h.input.Active, presses)
				}

				// Scroll back to top and confirm tapping (with the same rest)
				// focuses the input and activates the soft keyboard on lift.
				scroll.ScrollTo(0, 0)
				tt.Frame()
				r, _ = tt.Find("Field")
				tapAt := r.Center()
				tt.FingerDown(tapAt)
				if rest > 0 {
					tt.Advance(rest)
				}
				if focused || tt.h.input.Active {
					t.Fatalf("holding without lift focused input prematurely: focused=%v active=%v", focused, tt.h.input.Active)
				}
				tt.FingerUp(tapAt)
				tt.Frame()
				if !focused || !tt.h.input.Active {
					t.Fatalf("tap did not focus input on lift: focused=%v active=%v", focused, tt.h.input.Active)
				}
				if kind == "TextInputClient+OnPointer" && presses != 1 {
					t.Fatalf("tap delivered %d presses, want 1", presses)
				}

				// Panning starting on the already-focused input leaves the
				// caret where it is and does not re-request the soft keyboard.
				before := tt.TextInputState()
				tt.FingerDown(Point{r.X + 12, r.Y + r.H/2})
				if rest > 0 {
					tt.Advance(rest)
				}
				for i := float32(1); i <= 6; i++ {
					tt.Advance(16 * time.Millisecond)
					tt.FingerMove(Point{r.X + 12, r.Y + r.H/2 - i*20})
				}
				tt.Advance(time.Second)
				tt.FingerUp(Point{r.X + 12, r.Y + r.H/2 - 120})
				tt.Frame()
				after := tt.TextInputState()
				if after.Start != before.Start || after.End != before.End || after.ShowKeyboard != before.ShowKeyboard {
					t.Fatalf("panning on focused input changed caret/keyboard: %+v -> %+v", before, after)
				}
			})
		}
	}
}

// Panning starting on an unfocused TextInput inside a ScrollView while another
// TextInput is already focused keeps focus on the first input (or dismisses it
// with KeyboardDismiss) without focusing the second input (#5163).
func TestTouchPanOnSecondTextInputInScrollViewKeepsFocus(t *testing.T) {
	for _, dismiss := range []bool{false, true} {
		name := "keep-focus"
		if dismiss {
			name = "keyboard-dismiss"
		}
		t.Run(name, func(t *testing.T) {
			v1, v2 := NewSignal("first"), NewSignal("second")
			var f1, f2 bool
			scroll := NewScrollState()
			tt := NewTester(func() {
				sv := ScrollView().TrackScroll(scroll).Style(style.Width(style.Fill), style.Height(style.Fill))
				if dismiss {
					sv.KeyboardDismiss()
				}
				sv.Children(func() {
					Column().Style(style.Width(style.Fill), style.Padding(12), style.Gap(12)).Children(func() {
						TextInput(v1).Label("First").OnFocus(func(f bool) { f1 = f }).Style(style.Width(style.Fill), style.Height(44), style.NoShrink(true))
						TextInput(v2).Label("Second").OnFocus(func(f bool) { f2 = f }).Style(style.Width(style.Fill), style.Height(44), style.NoShrink(true))
						Box().Style(style.Height(800), style.NoShrink(true))
					})
				})
			}, 320, 300)
			t.Cleanup(tt.Close)

			r1, _ := tt.Find("First")
			tt.FingerDown(r1.Center())
			tt.FingerUp(r1.Center())
			if !f1 || !tt.h.input.Active {
				t.Fatalf("First did not focus: f1=%v active=%v", f1, tt.h.input.Active)
			}

			r2, _ := tt.Find("Second")
			start := r2.Center()
			tt.FingerDown(start)
			tt.Advance(pressDelay + 50*time.Millisecond)
			for i := float32(1); i <= 6; i++ {
				tt.Advance(16 * time.Millisecond)
				tt.FingerMove(Point{start.X, start.Y - i*20})
			}
			tt.FingerUp(Point{start.X, start.Y - 120})
			tt.Frame()

			if scroll.Y() <= 0 {
				t.Fatalf("ScrollView did not scroll: scrollY=%v", scroll.Y())
			}
			if f2 {
				t.Fatalf("Second gained focus during pan")
			}
			if dismiss {
				if f1 || tt.h.input.Active {
					t.Fatalf("KeyboardDismiss did not clear focus: f1=%v active=%v", f1, tt.h.input.Active)
				}
			} else {
				if !f1 || !tt.h.input.Active {
					t.Fatalf("First lost focus during pan: f1=%v active=%v", f1, tt.h.input.Active)
				}
			}
		})
	}
}

// Dragging a DragAxis container (such as a pager or sheet) starting on a
// TextInput outside a ScrollView must not focus the input or open the keyboard.
func TestTouchDragAxisOverTextInputDoesNotFocus(t *testing.T) {
	val := NewSignal("hello")
	var focused bool
	var dragged float32
	var lastX float32
	tt := NewTester(func() {
		Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16)).
			DragAxis(style.Horizontal).
			OnPointer(func(ev PointerEvent) {
				if ev.Kind == PointerPress {
					lastX = ev.X
				} else if ev.Kind == PointerMove {
					dragged += ev.X - lastX
					lastX = ev.X
				}
			}).
			Children(func() {
				TextInput(val).Label("Field").OnFocus(func(f bool) { focused = f }).Style(style.Width(240), style.Height(44))
			})
	}, 320, 200)
	t.Cleanup(tt.Close)

	r, _ := tt.Find("Field")
	start := r.Center()
	tt.FingerDown(start)
	tt.Advance(pressDelay + 50*time.Millisecond)
	for i := float32(1); i <= 5; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(Point{start.X - i*20, start.Y})
	}
	tt.FingerUp(Point{start.X - 100, start.Y})
	tt.Frame()

	if dragged == 0 {
		t.Fatal("DragAxis container did not receive horizontal drag")
	}
	if focused || tt.h.input.Active {
		t.Fatalf("dragging over TextInput focused it: focused=%v active=%v", focused, tt.h.input.Active)
	}
}

// Long-pressing a TextInput inside a ScrollView still focuses it, selects the
// word under the finger, and shows the edit menu.
func TestTouchLongPressTextInputInScrollViewSelectsWord(t *testing.T) {
	withOverscroll(t, overscrollStretch)
	val := NewSignal("hello world")
	tt := NewTester(func() {
		ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Column().Style(style.Width(style.Fill), style.Padding(12), style.Gap(12)).Children(func() {
				TextInput(val).Label("Field").Style(style.Width(260), style.Height(44), style.NoShrink(true))
				Box().Style(style.Height(800), style.NoShrink(true))
			})
		})
	}, 320, 300)
	t.Cleanup(tt.Close)

	r, _ := tt.Find("Field")
	at := Point{r.X + 20, r.Y + r.H/2} // on "hello"
	tt.FingerDown(at)
	tt.Advance(longPressDelay + 100*time.Millisecond)
	tt.FingerUp(at)
	tt.Frame()

	if !tt.Focused("Field") || !tt.h.input.Active {
		t.Fatalf("long press did not focus Field: focused=%v active=%v", tt.Focused("Field"), tt.h.input.Active)
	}
	if a, b := selected(tt); a != 0 || b != 5 {
		t.Fatalf("long press selected %d..%d, want 0..5", a, b)
	}
	if menu, _ := tt.EditMenu(); len(menu) == 0 {
		t.Fatal("long press did not show edit menu")
	}
}

// Panning vertically on an overflowing TextArea outside a ScrollView scrolls
// its text without focusing it or activating the soft keyboard; tapping still
// focuses it on lift.
func TestTouchPanOverflowingTextAreaScrollsWithoutFocus(t *testing.T) {
	val := NewSignal(strings.Repeat("line of text\n", 40))
	var focused bool
	var area *TextAreaElement
	tt := NewTester(func() {
		area = TextArea(val)
		area.Label("Notes").OnFocus(func(f bool) { focused = f }).Style(style.Width(280), style.Height(100))
	}, 320, 200)
	t.Cleanup(tt.Close)

	r, _ := tt.Find("Notes")
	start := r.Center()
	tt.FingerDown(start)
	tt.Advance(pressDelay + 50*time.Millisecond)
	for i := float32(1); i <= 5; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(Point{start.X, start.Y - i*15})
	}
	tt.Advance(time.Second) // stop before lift so no fling stays running
	tt.FingerUp(Point{start.X, start.Y - 75})
	tt.Frame()

	if _, sy := area.ed.ownScroll(); sy <= 0 {
		t.Fatalf("TextArea did not scroll on pan: scrollY=%v", sy)
	}
	if focused || tt.h.input.Active {
		t.Fatalf("panning overflowing TextArea focused it: focused=%v active=%v", focused, tt.h.input.Active)
	}

	tt.FingerDown(start)
	tt.FingerUp(start)
	tt.Frame()
	if !focused || !tt.h.input.Active {
		t.Fatalf("tapping TextArea did not focus it: focused=%v active=%v", focused, tt.h.input.Active)
	}
}
