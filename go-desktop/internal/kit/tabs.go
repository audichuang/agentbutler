package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Tabs is a tab list: a well holding the tabs, the chosen one raised.
// The arrows, Home and End choose as they move; show the content of
// selected with ui.DynamicOn.
func Tabs(selected *ui.Signal[int], label string, names ...string) ui.Element {
	tabs := ui.TabsBase(selected)
	tabs.List.Label(label).Style(
		s.Direction(s.Horizontal), s.AlignSelf(s.Start), s.NoShrink(true), s.Padding(TrackInset), s.Radius(RadiusField),
		s.Background(Default),
	)
	tabs.List.Children(func() {
		slide := new(Slide)
		for i, name := range names {
			on := func() bool { return selected.Get() == i }
			tab := tabs.Tab().Label(name).FocusRingOffset(0)
			tab.Style(
				s.Height(ButtonSm), s.PaddingX(Space3), s.Radius(RadiusSm), s.Align(s.Center), s.Justify(s.Center),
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
