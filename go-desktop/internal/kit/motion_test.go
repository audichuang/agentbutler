package kit

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const frame = 16 * time.Millisecond

// The highlight slides for the pointer, is there at once for the keyboard, and
// a group that just appeared plays nothing.
func TestHighlightSlides(t *testing.T) {
	tt := newTester(t, func() { Tabs(ui.NewSignal(0), "Sections", "One", "Two", "Three") })
	tt.Advance(frame)
	if tt.Animating() {
		t.Fatal("the first paint moves")
	}
	if err := tt.Click("Three"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(frame)
	if !tt.Animating() {
		t.Error("a click does not slide the highlight")
	}
	tt.Advance(baseTime + frame)
	if tt.Animating() {
		t.Error("the slide goes on past its time")
	}
	focus(t, tt, "Three")
	tt.Advance(time.Second)
	press(tt, ui.KeyLeft)
	tt.Advance(2 * frame)
	if tt.Animating() {
		t.Error("an arrow slides the highlight")
	}
	// The one the keyboard placed is where the next slide starts.
	if err := tt.Click("One"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(2 * frame)
	if !tt.Animating() {
		t.Error("no slide after the keyboard chose")
	}
}

// A mark moves in only where a press just put it.
func TestCheckMarkMovesOnlyOnChange(t *testing.T) {
	on, shown := ui.NewSignal(true), ui.NewSignal(0)
	tt := newTester(t, func() {
		ui.DynamicOn(shown.Get, func(int) { Checkbox(on, "Agent", CheckOptions{}) })
	})
	tt.Advance(frame)
	shown.Set(1) // made again, as by data read anew
	tt.Advance(frame)
	if tt.Animating() {
		t.Error("a box made again moves its mark")
	}
	on.Set(false)
	tt.Advance(time.Second)
	if err := tt.Click("Agent"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(frame)
	if !tt.Animating() {
		t.Error("checking moves nothing")
	}
}

// A star pops where it was just set, also when that has it made again, and not
// on being made.
func TestPopPlaysOnlyWhenAsked(t *testing.T) {
	made := ui.NewSignal(0)
	var pop Pop
	tt := newTester(t, func() {
		pop = NewPop()
		ui.DynamicOn(made.Get, func(int) { pop.On(ui.Box().Style(s.Width(16), s.Height(16))) })
	})
	made.Set(1)
	tt.Advance(frame)
	if tt.Animating() {
		t.Error("a star made again pops")
	}
	pop.Play()
	made.Set(2)
	tt.Advance(3 * frame)
	if !tt.Animating() {
		t.Error("a star just set does not pop")
	}
	tt.Advance(baseTime)
	if tt.Animating() {
		t.Error("it goes on past its time")
	}
}

// A fold opens its height for a press, and not where it is made open.
func TestFoldOpensItsHeight(t *testing.T) {
	open, made := ui.NewSignal(false), ui.NewSignal(0)
	var last ui.Element
	tt := newTester(t, func() {
		ui.DynamicOn(made.Get, func(int) {
			ui.Column().Children(func() {
				PlainAccordion([]FoldItem{{Title: "Group", Open: open, Body: func() { ui.Box().Style(s.Height(100)) }}})
				last = ui.Box().Style(s.Height(10), s.Width(10))
			})
		})
	})
	top := func() float32 { return last.LayoutBounds().Y }
	shut := top()
	if err := tt.Click("Group"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(baseTime / 3)
	tt.Advance(frame)
	part := top()
	tt.Advance(time.Second)
	if full := top(); !(shut < part && part < full) {
		t.Errorf("what is under the fold is at %v shut, %v on the way, %v open", shut, part, full)
	}
	made.Set(1)
	tt.Advance(frame)
	if tt.Animating() {
		t.Error("a fold made open opens again")
	}
}

// Everything over the window dims it by fading; what a shortcut opens is
// there at once.
func TestDialogsFadeWithTheirBackdrop(t *testing.T) {
	for _, c := range []struct {
		name  string
		still bool
	}{{"fades", false}, {"still", true}} {
		t.Run(c.name, func(t *testing.T) {
			open := ui.NewSignal(false)
			tt := newTester(t, func() {
				Modal(open, ModalOptions{Title: "Dialog", Still: c.still}, func() {}, nil)
			})
			tt.Advance(frame)
			corner := func() uint8 { return tt.Image().RGBAAt(2, 2).R }
			before := corner()
			open.Set(true)
			tt.Advance(frame)
			early := corner()
			tt.Advance(time.Second)
			dimmed := corner()
			if before == dimmed {
				t.Fatal("the dialog does not dim the window")
			}
			if faded := early != dimmed; faded == c.still {
				t.Errorf("the corner is %d, %d in the first frame, then %d", before, early, dimmed)
			}
		})
	}
}

// A wait too short to see shows no skeleton, but says at once that it loads.
func TestSkeletonWaits(t *testing.T) {
	tt := ui.NewTester(func() { SkeletonRows() }, 400, 400)
	defer tt.Close()
	tt.Advance(200 * time.Millisecond)
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Loading"); !ok {
		t.Error("nothing says that it loads")
	}
	if tt.Animating() {
		t.Error("the skeleton shows before the wait is worth it")
	}
	tt.Advance(100 * time.Millisecond)
	if !tt.Animating() {
		t.Error("no skeleton after a quarter of a second")
	}
}

// A primary button that cannot be pressed is grey, under the pointer too, and
// one that is busy stays orange.
func TestDisabledPrimaryIsGrey(t *testing.T) {
	fill := func(made func()) string {
		tt := newTester(t, func() { ui.Column().Style(s.Align(s.Start), s.Padding(Space4)).Children(made) })
		tt.SetDark(false)
		tt.Advance(time.Second)
		tt.MoveTo(ui.Point{X: Space4 + 6, Y: Space4 + 6})
		tt.Advance(time.Second)
		c := tt.Image().RGBAAt(Space4+6, Space4+6)
		if max(c.R, c.G, c.B)-min(c.R, c.G, c.B) < 12 {
			return "grey"
		}
		return "colored"
	}
	yes := func() bool { return true }
	if got := fill(func() { Button(Primary, ButtonMd, "", "Go", func() {}).Disabled(true) }); got != "grey" {
		t.Errorf("a disabled primary is %s", got)
	}
	if got := fill(func() { Button(Primary, ButtonMd, "", "Go", func() {}) }); got != "colored" {
		t.Errorf("a primary is %s", got)
	}
	if got := fill(func() { PendingButton(Primary, ButtonMd, "", "Go", yes, nil).Disabled(true) }); got != "colored" {
		t.Errorf("a pending primary is %s", got)
	}
	for _, busy := range []bool{false, true} {
		want := map[bool]string{false: "grey", true: "colored"}[busy]
		if got := fill(func() { BusyButton(Primary, ButtonMd, "", "Go", func() bool { return busy }, nil).Disabled(true) }); got != want {
			t.Errorf("a disabled primary with busy %v is %s", busy, got)
		}
	}
}

// The X of a toast covers no text of it.
func TestToastCloseHasItsRoom(t *testing.T) {
	const title = "A title long enough to go on over the end of its first line, where the button sits"
	tt := newTester(t, func() {
		c := ui.Current()
		Toasts("Close toast")
		Button(Primary, ButtonMd, "", "Show", func() {
			ShowToast(c, ToastOptions{Status: StatusSuccess, Title: title, Persist: true})
		})
	})
	if err := tt.Click("Show"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	card, ok := tt.AccessByRole(ui.RoleStatus, title)
	x, okX := tt.AccessByRole(ui.RoleButton, "Close toast")
	if !ok || !okX {
		t.Fatal("no toast or no button")
	}
	if x.Bounds.X < card.Bounds.X || x.Bounds.X+x.Bounds.W > card.Bounds.X+card.Bounds.W || x.Bounds.Y < card.Bounds.Y {
		t.Errorf("the button at %v is not inside the card at %v", x.Bounds, card.Bounds)
	}
}

// The icon turns while it is busy, and the button takes no press but keeps the
// focus.
func TestIconButtonBusy(t *testing.T) {
	busy, pressed := ui.NewSignal(false), 0
	tt := newTester(t, func() {
		IconButtonBusy("ArrowPath", 16, 32, Muted, "Refresh", busy.Get, func() { pressed++ })
	})
	focus(t, tt, "Refresh")
	press(tt, ui.KeyEnter)
	busy.Set(true)
	tt.Advance(time.Second)
	press(tt, ui.KeyEnter)
	if pressed != 1 {
		t.Errorf("pressed %d times, want once before it was busy", pressed)
	}
	if got := focused(tt); got != "Refresh" {
		t.Errorf("the focus went to %q", got)
	}
	if !tt.Animating() {
		t.Error("the icon does not turn")
	}
}

// However it is chosen, no frame is without the highlight.
func TestHighlightIsNeverMissing(t *testing.T) {
	names := []string{"One", "Two", "Three"}
	for group, view := range map[string]func(*ui.Signal[int]){
		"Tabs":     func(at *ui.Signal[int]) { Tabs(at, "Group", names...) },
		"FullTabs": func(at *ui.Signal[int]) { FullTabs(at, "Group", names...) },
		"ToggleGroup": func(at *ui.Signal[int]) {
			ToggleGroup(at, "Group", []ToggleItem{{Label: "One"}, {Label: "Two"}, {Label: "Three"}})
		},
	} {
		at := ui.NewSignal(0)
		tt := newTester(t, func() { ui.Column().Style(s.Width(400), s.Align(s.Stretch)).Children(func() { view(at) }) })
		tt.SetDark(false)
		tt.Advance(time.Second)
		one, _ := tt.AccessNamed("One")
		y := int(one.Bounds.Y) + 4 // over the text
		raised := tt.Image().RGBAAt(int(one.Bounds.X)+8, y)
		frames := func(how string) {
			t.Helper()
			for i := range 16 {
				img, wide := tt.Image(), 0
				for x := range 400 {
					if img.RGBAAt(x, y) == raised {
						wide++
					}
				}
				if wide < 24 {
					t.Errorf("%s, %s, frame %d: %d pixels of highlight", group, how, i, wide)
				}
				tt.Frame()
			}
		}
		if err := tt.Click("Three"); err != nil {
			t.Fatal(err)
		}
		frames("pointer")
		focus(t, tt, "Three")
		for _, key := range []ui.Key{ui.KeyLeft, ui.KeyEnter, ui.KeyLeft, ui.KeyEnter} {
			tt.KeyPress(0, key)
			frames("keyboard")
		}
		if at.Peek() != 0 {
			t.Errorf("%s: the keys chose %d", group, at.Peek())
		}
	}
}
