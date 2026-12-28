package project

// components/skill-layout-migration-banner.tsx, the alert variant. Its dialog
// is the skills page's.

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/api/query"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// unreached says that the update check of the skill detail could not get to
// some sources, with the one action that goes through them.
func (d *detail) unreached() {
	t, path := d.e.T, d.project.Path
	open := ui.NewSignal(false)
	kit.DynamicOn(func() int { d.e.Version(); return len(d.e.API.Unreached("project", path)) }, func(n int) {
		if n == 0 {
			return
		}
		ui.Column().Style(s.Padding(kit.Space3, kit.Space3, 0, kit.Space3), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
			kit.Notice(kit.NoticeOptions{
				Status: kit.StatusWarning, Title: t.T("unreachedSources", "count", n),
				Action: func() {
					kit.Button(kit.Secondary, kit.ButtonSm, "", t.T("unreachedSourcesShow"), func() { open.Set(true) })
				},
			})
		})
	})
	d.e.UnreachedDialog(open, func() (string, string) { return "project", path })
}

func (d *detail) banner() {
	t := d.e.T
	preview := page.Use(d.e, query.RepairPreview(d.e.API, "project", d.project.Path))
	// A file that cannot be read hides no hint; writing to it says why.
	var hints logic.Hints
	_, _ = d.e.Store.Get(logic.HintsKey, &hints)
	wanted := ui.NewSignal(hints.Shows("repair"))
	dismiss := func() {
		var now logic.Hints
		_, _ = d.e.Store.Get(logic.HintsKey, &now)
		if err := d.e.Store.Set(logic.HintsKey, now.Dismiss("repair")); err != nil {
			d.e.Toast(kit.ToastOptions{Status: kit.StatusDanger, Title: err.Error()})
			return
		}
		wanted.Set(false)
	}
	type shown struct {
		title, hint, failure string
		count                int
	}
	kit.DynamicOn(func() shown {
		st := preview.State()
		if st.Err != nil && !st.Fetching {
			return shown{failure: st.Err.Error()}
		}
		rows := logic.MigrationBannerModel(st.Data, st.HasData && st.Err == nil).Rows
		if len(rows) == 0 || !wanted.Get() {
			return shown{}
		}
		if !slices.ContainsFunc(rows, func(r api.RepairReportDto) bool { return !logic.IsBlocked(r) }) {
			return shown{title: "skillLayoutNeedsReviewTitle", hint: "skillLayoutNeedsReviewHint", count: len(rows)}
		}
		return shown{title: "skillLayoutOutdatedTitle", hint: "skillLayoutOutdatedHint", count: len(rows)}
	}, func(now shown) {
		if now == (shown{}) {
			return
		}
		ui.Column().Style(s.Padding(kit.Space3, kit.Space3, 0, kit.Space3), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
			// React says nothing when the preview fails, which reads as nothing to
			// migrate.
			if now.failure != "" {
				kit.Notice(kit.NoticeOptions{
					Status: kit.StatusDanger, Title: t.T("errorBoundaryTitle"), Description: now.failure,
					Trailing: func() { kit.Button(kit.Secondary, kit.ButtonSm, "", t.T("retry"), preview.Refetch) },
				})
				return
			}
			title := t.T(now.title)                   //keys: skillLayoutNeedsReviewTitle skillLayoutOutdatedTitle
			hint := t.T(now.hint, "count", now.count) //keys: skillLayoutNeedsReviewHint skillLayoutOutdatedHint
			kit.Notice(kit.NoticeOptions{
				Status: kit.StatusAccent, Title: title, Description: hint,
				Trailing: func() {
					kit.IconButton("XMark", 12, 20, kit.Muted, t.T("hintDismiss"), dismiss)
				},
				Action: func() {
					kit.Button(kit.Secondary, kit.ButtonSm, "", t.T("skillLayoutReview"), func() {
						d.dialogs.Migrate("project", d.project.Path)
					})
				},
			})
		})
	})
}
