package skillssh

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
)

// resultStatus is components/result-status-item.tsx inside a dialog, where the
// name inherits the muted text. It stands in for page.ResultStatus, which draws
// the name in the foreground color and its icon halfway down the row. trail ends
// the row; it may be nil.
func resultStatus(name, status, statusText, reason string, trail func()) {
	ui.Row().Style(s.Padding(kit.Space3), s.Gap(kit.Space2), s.Align(s.Start), s.Radius(kit.RadiusSm), s.Background(kit.SurfaceSecondary)).Children(func() {
		// ui.Icon centers itself in a row unless told otherwise.
		icon := func(name string, color s.Color) ui.Element {
			return kit.Icon(name, 16, color).Style(s.AlignSelf(s.Start), s.MarginTop(kit.Nudge))
		}
		switch status {
		case "pending":
			kit.Spin(icon("ArrowPath", kit.Muted), time.Second)
		case "success":
			icon("CheckCircle", kit.Success)
		case "error":
			icon("XCircle", kit.Danger)
		}
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0))).Children(func() {
			kit.Text(name, kit.TextSm, kit.LineSm, kit.Muted).Style(s.FontWeight(s.Medium))
			if reason != "" {
				kit.Text(reason, kit.TextXS, kit.LineXS, kit.Muted).Role(ui.RoleAlert).Label(reason)
				return
			}
			kit.Text(statusText, kit.TextXS, kit.LineXS, kit.Muted)
		})
		if trail != nil {
			trail()
		}
	})
}
