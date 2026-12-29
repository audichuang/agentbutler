package page

// Errors that are too long for a toast.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
)

// tellError hands o to ErrorDialog.
func (e *Env) tellError(o kit.ToastOptions) {
	if e.read { // kept until now, as the dialog fades with them
		e.errors, e.read = nil, false
	}
	e.errors = append(e.errors, o)
	e.told++
}

// tooLong reports that a toast of o would be more than about three lines.
func tooLong(o kit.ToastOptions) bool {
	columns, lines := 0, 0
	for line := range strings.Lines(o.Title + "\n" + o.Description) {
		lines++
		for _, r := range line {
			columns++
			if r >= 0x2e80 { // Chinese, Japanese and Korean are twice as wide
				columns++
			}
		}
	}
	return lines > 4 || columns > 180
}

// ToastFailures tells of several things that failed, each a line, at once: of
// toasts only the last one can be read.
func (e *Env) ToastFailures(lines []string) {
	switch len(lines) {
	case 0:
	case 1:
		e.Toast(kit.ToastOptions{Status: kit.StatusDanger, Title: lines[0]})
	default:
		e.Toast(kit.ToastOptions{Status: kit.StatusDanger, Title: e.T.T("errorBoundaryTitle"), Description: strings.Join(lines, "\n")})
	}
}

// ErrorDialog shows the errors that Toast found too long, those that come while it
// is open below the others. The window's view mounts it once.
func (e *Env) ErrorDialog() {
	t, c := e.T, ui.Current()
	open, copied := ui.NewSignal(false), ui.NewSignal(false)
	told := func() int { e.Version(); return e.told }
	ui.Watch(told, func(now, was int) {
		if now != was {
			copied.Set(false)
			open.Set(true)
		}
	})
	ui.Watch(open.Get, func(now, _ bool) { e.read = !now })
	all := func() string {
		var out []string
		for _, o := range e.errors {
			out = append(out, strings.TrimSpace(o.Title+"\n"+o.Description))
		}
		return strings.Join(out, "\n\n")
	}
	kit.IconModal(open, kit.ModalOptions{Title: t.T("errorBoundaryTitle"), Width: 560, Close: t.T("menu.close")}, "ExclamationTriangle", kit.Danger, func() {
		ui.Column().Style(s.Padding(kit.Space2, 3), s.Gap(kit.Space4), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
			kit.DynamicOn(told, func(int) {
				for _, o := range e.errors {
					ui.Column().Style(s.Gap(kit.Space1), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
						if o.Title != t.T("errorBoundaryTitle") { // the dialog says it
							kit.Text(o.Title, kit.TextSm, kit.LineSm, kit.Foreground).Selectable()
						}
						if o.Description != "" {
							kit.Text(o.Description, kit.TextSm, kit.LineSm, kit.Muted).Selectable()
						}
					})
				}
			})
		})
	}, func() {
		kit.DynamicOn(copied.Get, func(done bool) {
			label := t.T("copy")
			if done {
				label = t.T("copied")
			}
			kit.Button(kit.Secondary, kit.ButtonMd, "", label, func() {
				c.WriteClipboardThen(all(), func(err error) { copied.Set(err == nil) })
			})
		})
		kit.Button(kit.Primary, kit.ButtonMd, "", t.T("menu.close"), func() { open.Set(false) })
	})
}
