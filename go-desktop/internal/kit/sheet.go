package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SheetModal is a Modal whose body lays itself out in a fixed share of the
// window's height, as the plugin market with its tabs and footer. close names
// the X in the corner.
func SheetModal(open *ui.Signal[bool], label, close string, width, height float32, body func()) {
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(Backdrop))
		dialogPanel(panel, width, label)
		panel.Style(s.MaxWidth(s.Percent(96)), s.Height(s.Percent(height)), s.MaxHeight(s.Percent(height)), s.Overflow(s.Clip))
		panel.Children(func() {
			if label != "" {
				heading(label)
			}
			body()
			closeAt(close, func() { open.Set(false) })
		})
	})
}

// FullTabs is Tabs across the whole width, each tab an equal share of it.
func FullTabs(selected *ui.Signal[int], label string, names ...string) ui.Element {
	tabs, slide := ui.TabsBase(selected), &Slide{}
	tabs.List.Label(label).Style(
		s.Direction(s.Horizontal), s.AlignSelf(s.Stretch), s.NoShrink(true), s.Padding(TrackInset), s.Radius(RadiusField),
		s.Background(Default),
	)
	tabs.List.Children(func() {
		for i, name := range names {
			on := func() bool { return selected.Get() == i }
			tab := tabs.Tab().Label(name).FocusRingOffset(0)
			tab.Style(
				s.Grow(1), s.Basis(s.Px(0)), s.Height(ButtonSm), s.Radius(RadiusSm), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				s.When(func() bool { return !on() }, s.Hover(s.Opacity(.7))),
			)
			tab.Children(func() {
				slide.Raise(tab, on, raisedTab)
				Line(name, TextSm, LineSm, Muted).Style(s.FontWeight(s.Medium), s.TextColor(func() s.Color {
					if on() {
						return Foreground
					}
					return Muted
				}))
			})
		}
	})
	return tabs.List
}

// BusyButton is a Button whose icon turns while busy is true, its label staying.
// Without an icon it shows a turning arrow while busy.
func BusyButton(v Variant, height float32, icon, label string, busy func() bool, click func()) ui.Element {
	_, _, fg := v.colors()
	b := buttonShell(v, height).Label(label).OnClick(click)
	var off s.Attr
	if v == Primary {
		idle := func() bool { return !busy() }
		b.Style(s.When(idle, primaryOff))
		off = s.When(idle, s.Disabled(s.TextColor(Muted)))
	}
	b.Children(func() {
		ui.DynamicOn(busy, func(on bool) {
			name := icon
			if name == "" {
				if !on {
					return
				}
				name = "ArrowPath"
			}
			mark := Icon(name, 16, fg).Style(off)
			if on {
				Spin(mark, time.Second)
			}
		})
		Line(label, TextSm, LineSm, fg).Style(s.FontWeight(s.Medium), off)
	})
	return b
}
