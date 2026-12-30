package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// IconOnlyBusy is IconOnly whose icon turns while busy, the animate-spin of
// the app's refresh icons. The button stays, and with it focus and tooltip.
func IconOnlyBusy(v Variant, height float32, icon, label string, busy func() bool, click func()) ui.Element {
	_, _, fg := v.colors()
	b := buttonShell(v, height).Label(label).Style(s.Width(height), s.PaddingX(0), s.Pressed(s.Scale(.95))).OnClick(click)
	b.Children(func() { busyIcon(icon, 16, fg, busy) })
	return b
}
