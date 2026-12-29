package page

// The rows of components/skill-list.tsx with their tag chips, which SkillList
// draws without.

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
)

// TaggedSkillList is a SkillList whose rows show a skill's tags. A row that
// needs a credential also binds one when its badge is pressed.
type TaggedSkillList struct {
	*SkillList
	// Tags are those of a skill, read and followed by its row.
	Tags func(name string) []string
}

// Virtual is SkillList.Virtual with these rows.
func (l *TaggedSkillList) Virtual(label string) ui.Element {
	list := ui.List(l.rows, listRow.key, func(r listRow, row ui.ListRow) {
		inertRule(r, row)
		if r.kind == skillRow {
			l.taggedItem(r)
			return
		}
		l.row(r)
	})
	list.Label(label).Style(s.Grow(1), s.Basis(s.Px(0)))
	// An element of a list shows only while the list has no rows.
	list.Children(func() {
		kit.Text(l.T.T("noSkillsMatch"), kit.TextSm, kit.LineSm, kit.Muted).
			Style(s.Padding(kit.Space6, kit.Space3), s.TextAlign(s.Center), s.Width(s.Fill))
	})
	return list.Element
}

func (l *TaggedSkillList) taggedItem(r listRow) {
	ui.Column().Style(s.Width(s.Fill), s.Height(kit.Row+kit.Space1), s.NoShrink(true), s.PaddingX(kit.Space3), s.Align(s.Stretch)).Children(func() {
		click := func() {
			var siblings []string
			for _, x := range l.rows() {
				if x.kind == skillRow && x.group == r.group {
					siblings = append(siblings, x.name)
				}
			}
			l.Click(r.name, siblings)
		}
		entry(r.name, func() { l.below(r) }, func() bool { return l.Selected(r.name) }, click, func() {
			kit.Monogram(kit.HueSkill, r.name, 32)
		}, func() {
			if r.starred {
				kit.Icon("Star", 12, kit.Warning)
			}
			if r.update == "uncheckable" && r.reason == "auth" && l.OnResolveAuth != nil {
				ui.ButtonBase().Style(s.NoShrink(true), s.Cursor(s.CursorPointer)).Label(l.T.T("skillNeedsCredential")).
					OnClick(func() { l.OnResolveAuth(r.name) }).Children(func() { StatusBadge(l.T, r.update, r.reason) })
			} else {
				StatusBadge(l.T, r.update, r.reason)
			}
			if r.count > 0 {
				kit.Line(fmt.Sprint(r.count), kit.TextXS, kit.LineXS, kit.Muted).
					Tooltip(l.T.T("skillInstalledAgentCount", "count", r.count))
			}
		})
	})
}

// below is the line under a name: up to two tags and a count of the rest, or
// what the skill is about when it has none.
func (l *TaggedSkillList) below(r listRow) {
	joined := func() string { return strings.Join(l.Tags(r.name), "\x00") }
	ui.Column().Style(s.Align(s.Stretch), s.MinWidth(s.Px(0))).Children(func() {
		kit.DynamicOn(joined, func(all string) {
			if all == "" {
				aboutLine(r.about)
				return
			}
			tags := strings.Split(all, "\x00")
			ui.Row().Style(s.Gap(kit.Space1), s.NoShrink(true), s.Align(s.Center)).Children(func() {
				for _, tag := range tags[:min(2, len(tags))] {
					kit.TextChip(kit.DefaultHover, tag).Style(s.MaxWidth(96))
				}
				if len(tags) > 2 {
					kit.TextChip(kit.DefaultHover, fmt.Sprintf("+%d", len(tags)-2))
				}
			})
		})
	})
}
