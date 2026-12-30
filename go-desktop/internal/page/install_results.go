package page

// Shared install outcome rows for the skills.sh and deep link import dialogs.

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
)

// installResultsKey changes whenever any row's visible outcome changes, without
// depending on per-row UI signals such as a technical-details fold.
func installResultsKey(rows []logic.InstallResult) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(r.AgentID)
		b.WriteByte('\x00')
		b.WriteString(r.Status)
		b.WriteByte('\x00')
		b.WriteString(r.Code)
		b.WriteByte('\x00')
		b.WriteString(r.Error)
		b.WriteByte('\x01')
	}
	return b.String()
}

// installFailure returns the text to display for a failed row, and the raw
// technical text to fold beneath it when reworded ("" when shown as-is).
func installFailure(e *Env, code, raw, source string) (shown, details string) {
	if logic.RefusalKey(code) != "" {
		return raw, ""
	}
	if code != "" && code != "CLONE_FAILED" {
		if why := e.Why(code, raw); why != raw {
			return why, raw
		}
	}
	if key := logic.InstallErrorKey(code, raw, source); key != "" {
		return e.T.T(key), raw //keys: installErrorNetwork installErrorNetworkGitHub installErrorAuth installErrorAuthGitHub installErrorNotFound installErrorNotFoundGitHub installErrorDiskFull installErrorNotWritable mutationBusy requestTimedOut
	}
	if code == "CLONE_FAILED" {
		if why := e.Why(code, raw); why != raw {
			return why, raw
		}
	}
	return raw, ""
}

// InstallWhy is what InstallResults says of a failed row, for a toast.
func (e *Env) InstallWhy(r logic.InstallResult, source string) string {
	shown, _ := installFailure(e, r.Code, r.Error, source)
	return shown
}

// SettleSkillInstall merges response with before, words refusal rows (so raw
// CLI-flag refusal texts never leak) while keeping raw texts on other rows for
// InstallResults's details fold and unseen toasts, and settles pending.
func SettleSkillInstall(e *Env, pending []logic.InstallResult, before []api.GitInstallResultEntry, response api.InstallSkillResponse, skills []string, err error) ([]api.GitInstallResultEntry, []logic.InstallResult) {
	rows := logic.MergeInstall(before, response.Agents, skills)
	for i, r := range rows {
		if logic.RefusalKey(r.Code) != "" && r.Error != nil {
			e.WordRefusals(rows[i : i+1])
		}
	}
	response.Agents = rows
	return rows, logic.SettleInstalls(pending, response, err, e.T.T("skillInstallFailed"))
}

// InstallResults draws each agent's install status row, rewording recognised
// failures with a fold for the raw text, and offering a per-agent retry button
// when onRetry is non-nil (disabled while any row is pending).
func InstallResults(e *Env, results *ui.Signal[[]logic.InstallResult], via *api.ZIPNote, source string, onRetry func(logic.InstallResult)) {
	t := e.T
	ui.Column().Style(s.Gap(kit.Space3), s.Align(s.Stretch)).Children(func() {
		kit.DynamicOn(func() string { return installResultsKey(results.Get()) }, func(string) {
			for _, r := range results.Peek() {
				said := ""
				switch r.Status {
				case "pending":
					said = t.T("installing")
				case "success":
					said = ViaZIP(t, t.T("installSuccess"), via)
				}
				var trail func()
				if r.Status == "error" && onRetry != nil {
					trail = func() {
						// One at a time: the answers of two would each ask about their findings.
						kit.Button(kit.Secondary, kit.ButtonSm, "", t.T("retry"), func() { onRetry(r) }).
							Label(t.T("retry") + " " + r.DisplayName).
							Disabled(func() bool { return logic.PendingInstallCount(results.Get()) > 0 })
					}
				}
				shown, details := "", ""
				if r.Error != "" {
					shown, details = installFailure(e, r.Code, r.Error, source)
				}
				installResultRow(e, r.DisplayName, r.Status, said, shown, details, trail)
			}
		})
	})
}

func installResultRow(e *Env, name, status, statusText, reason, details string, trail func()) {
	ui.Row().Role(ui.RoleGroup).Label(name).Value(status).Style(
		s.Padding(kit.Space3), s.Gap(kit.Space2), s.Align(s.Start), s.Radius(kit.RadiusSm), s.Background(kit.SurfaceSecondary), s.NoShrink(true),
	).Children(func() {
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
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Align(s.Stretch)).Children(func() {
			kit.Text(name, kit.TextSm, kit.LineSm, kit.Muted).Style(s.FontWeight(s.Medium))
			if reason != "" {
				kit.Text(reason, kit.TextXS, kit.LineXS, kit.Muted).Role(ui.RoleAlert).Label(reason)
				if details != "" {
					open := ui.NewSignal(false)
					fold := ui.CollapsibleBase(open)
					label := e.T.T("errorBoundaryDetailsToggle")
					fold.Trigger.Style(s.MarginTop(kit.Space1), s.Gap(kit.Space1), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer)).Label(label)
					fold.Trigger.Children(func() {
						kit.Line(label, kit.TextXS, kit.LineXS, kit.Muted)
						kit.Chevron(open.Get, false, kit.Space3, kit.Muted)
					})
					fold.Panel(func(panel ui.Element) {
						panel.Style(s.PaddingTop(kit.Space1), kit.FoldMotion)
						kit.Text(details, kit.TextXS, kit.LineXS, kit.Muted).Style(s.Font("monospace"), s.BreakAll(true)).Selectable()
					})
				}
				return
			}
			kit.Text(statusText, kit.TextXS, kit.LineXS, kit.Muted)
		})
		if trail != nil {
			trail()
		}
	})
}
