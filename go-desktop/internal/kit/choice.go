package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CheckOptions are the variants of a check box.
type CheckOptions struct {
	// Secondary is the filled variant used on cards and in lists.
	Secondary bool
}

// Checkbox is HeroUI's check box with an optional label. Without one, name the
// result with Label.
func Checkbox(checked *ui.Signal[bool], label string, o CheckOptions) ui.Element {
	b := ui.CheckboxBase(checked)
	checkLook(b, label, o, func() ui.CheckState {
		if checked.Get() {
			return ui.CheckOn
		}
		return ui.CheckOff
	})
	return b
}

// CheckboxMixed is a Checkbox that can be indeterminate, as a "select all".
func CheckboxMixed(state *ui.Signal[ui.CheckState], label string, o CheckOptions) ui.Element {
	b := ui.CheckboxStateBase(state)
	checkLook(b, label, o, state.Get)
	return b
}

func checkLook(b ui.Element, label string, o CheckOptions, state func() ui.CheckState) {
	b.Style(s.Gap(Space3), s.Align(s.Center), s.AlignSelf(s.Start), s.Cursor(s.CursorPointer), s.NoShrink(true), faded).FocusRing(false)
	if label != "" {
		b.Label(label)
	}
	enterDoesNothing(b)
	ringAtStart(b, Space4, Space4, RadiusCheck)
	b.Children(func() {
		checkMark(RadiusCheck, o, state)
		if label != "" {
			Line(label, TextSm, LineSm, Foreground).Style(s.FontWeight(s.Medium))
		}
	})
}

// CheckMark is a check box to look at, for a row that takes the press itself and
// tells its state.
func CheckMark(on func() bool) ui.Element {
	return checkMark(RadiusCheck, CheckOptions{Secondary: true}, func() ui.CheckState {
		if on() {
			return ui.CheckOn
		}
		return ui.CheckOff
	})
}

// checkMark is the 16 DIP square of a check box, or the circle.
func checkMark(radius float32, o CheckOptions, state func() ui.CheckState) ui.Element {
	box := ui.Box().Style(
		s.Width(Space4), s.Height(Space4), s.Radius(radius), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
	)
	off := s.Of(s.Background(Surface), s.BorderWidth(1), s.BorderColor(nativeCheckBorder))
	if o.Secondary {
		off = s.Of(s.Background(Surface), s.BorderWidth(1), s.BorderColor(Muted.Alpha(.5)))
	}
	box.Style(s.Dynamic(func() s.Attr {
		if state() == ui.CheckOff {
			return off
		}
		return s.Of(s.Background(Accent), s.BorderWidth(0))
	}))
	box.Children(func() {
		ui.DynamicOn(state, func(st ui.CheckState) {
			switch st {
			case ui.CheckOn:
				Icon("Check", 10, AccentForeground).Style(CheckMotion)
			case ui.CheckMixed:
				Icon("Dash", 12, AccentForeground).Style(CheckMotion)
			}
		})
	})
	return box
}

// CheckboxRow is a row of the agent lists, a check box as wide as its room
// with a round mark at its end: body makes what it is of, label names it. The
// lists lay theirs in a group of their own. An icon at the top of body needs
// AlignSelf(Start), and the texts of a disabled row an Opacity(.5) of their
// own, as HeroUI fades a disabled Label and Description twice.
func CheckboxRow(checked *ui.Signal[bool], label string, body func()) ui.Element {
	b := ui.CheckboxBase(checked)
	b.Style(
		s.Padding(Space2, Space3), s.Radius(RadiusField), s.Align(s.Center), s.Justify(s.Start), s.AlignSelf(s.Stretch),
		s.Cursor(s.CursorPointer), s.NoShrink(true), s.When(checked.Get, s.Background(Default)),
		faded,
	).Label(label).FocusRing(false)
	enterDoesNothing(b)
	b.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if b.FocusVisible() {
			p.FocusRing(ui.Rect{X: r.X + r.W - Space3 - Space4, Y: r.Y + (r.H-Space4)/2, W: Space4, H: Space4}, Space2)
		}
	})
	b.Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(s.Px(0)), s.Align(s.Start), s.Gap(Space3)).Children(body)
		checkMark(Space2, CheckOptions{Secondary: true}, func() ui.CheckState {
			if checked.Get() {
				return ui.CheckOn
			}
			return ui.CheckOff
		})
	})
	return b
}

// CheckboxGroup is HeroUI's CheckboxGroup: a label over check boxes 16px
// apart.
func CheckboxGroup(label string, body func()) ui.Element {
	g := ui.Column().Style(s.Gap(Space4), s.Align(s.Start)).Role(ui.RoleGroup)
	g.Children(func() {
		g.LabelledBy(Label(label))
		body()
	})
	return g
}

// Switch is HeroUI's switch with an optional label. Without one, name the
// result with Label.
func Switch(on *ui.Signal[bool], label string) ui.Element {
	b := ui.SwitchBase(on)
	b.Style(
		s.Gap(Space3), s.Align(s.Center), s.AlignSelf(s.Start), s.Cursor(s.CursorPointer), s.NoShrink(true),
		faded,
	).FocusRing(false)
	if label != "" {
		b.Label(label)
	}
	enterDoesNothing(b)
	ringAtStart(b, 34, 20, RadiusField)
	b.Children(func() {
		slide := ui.Animate(&ui.Transition{Animation: lasting(baseTime), Colors: true, Pose: true})
		track := ui.Row().Style(
			s.Width(34), s.Height(20), s.Radius(RadiusField), s.Align(s.Center), s.PaddingLeft(TrackInset),
			s.NoShrink(true), s.Background(Scrollbar), s.GroupHover(s.Background(Scrollbar.Alpha(.8))),
			s.When(on.Get, s.Background(Accent), s.GroupHover(s.Background(AccentHover))), slide,
		)
		b.Group()
		track.Children(func() {
			// 16 of the 34px track, 2px inside either end.
			ui.Box().Style(
				s.Width(Space4), s.Height(Space4), s.Radius(Space2), s.Background(s.RGB(255, 255, 255)), s.Shadow(SurfaceShadow),
				s.Disabled(s.Background(DefaultForeground.Alpha(.2))),
				s.When(on.Get, s.Background(AccentForeground), s.Shadow(thumbOnShadow), s.Disabled(s.Background(AccentForeground), s.Opacity(.4))),
				s.X(func() float32 {
					if on.Get() {
						return 14 // 34 less the thumb and both ends
					}
					return 0
				}), slide,
			)
		})
		if label != "" {
			Line(label, TextSm, LineSm, Foreground).Style(s.FontWeight(s.Medium))
		}
	})
	return b
}

// thumbOnShadow is the chosen thumb's, the same in dark.
var thumbOnShadow = []s.BoxShadow{
	{Blur: 5, Color: s.RGBA(0, 0, 0, .02)},
	{Y: 2, Blur: 10, Color: s.RGBA(0, 0, 0, .06)},
	{Blur: 1, Color: s.RGBA(0, 0, 0, .3)},
}

// ToggleItem is one button of a ToggleGroup.
type ToggleItem struct{ Icon, Label string }

// ToggleGroup is a segmented control choosing one of items, looking as
// Tabs do. The arrows move the focus among them; Space and Enter choose.
func ToggleGroup(selected *ui.Signal[int], label string, items []ToggleItem) ui.Element {
	g := ui.Row().Style(
		s.AlignSelf(s.Start), s.NoShrink(true), s.Padding(TrackInset), s.Radius(RadiusField), s.Background(Default),
	).Role(ui.RoleRadioGroup).Label(label)
	g.Children(func() {
		slide := new(Slide)
		els := make([]ui.Element, len(items))
		for i, item := range items {
			on := func() bool { return selected.Get() == i }
			fg := func() s.Color {
				if on() {
					return Foreground
				}
				return Muted
			}
			el := ui.ButtonBase().Style(
				s.Height(ButtonSm), s.PaddingX(Space3), s.Gap(Space2), s.Radius(RadiusSm), s.Cursor(s.CursorPointer), faded,
			).Role(ui.RoleRadio).Label(item.Label).Checked(on).FocusRingOffset(-2)
			el.OnClick(func() { selected.Set(i) })
			el.Children(func() {
				slide.Raise(el, on, raisedTab)
				if item.Icon != "" {
					Icon(item.Icon, Space4, Muted).Style(s.TextColor(fg))
				}
				Line(item.Label, TextSm, LineSm, Muted).Style(s.TextColor(fg), s.FontWeight(s.Medium))
			})
			els[i] = el
		}
		rove(els, selected.Peek(), []ui.Key{ui.KeyLeft, ui.KeyUp}, []ui.Key{ui.KeyRight, ui.KeyDown}, roveHooks{})
	})
	return g
}
