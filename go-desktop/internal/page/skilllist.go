package page

// components/skill-list.tsx grouped by source, the list of the skills page and
// of a project's resources.

import (
	"fmt"
	"slices"
	"strings"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/i18n"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
)

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// SkillGroup is one skill name with its rows, one per agent that reads it.
type SkillGroup struct {
	Name  string
	Items []api.SkillResponse
}

// Description is the first any row has.
func (g SkillGroup) Description() string {
	for _, s := range g.Items {
		if d := text(s.Description); d != "" {
			return d
		}
	}
	return ""
}

// HeldBy reports that agent reads the skill, or that agent is "".
func (g SkillGroup) HeldBy(agent string) bool {
	return agent == "" || slices.ContainsFunc(g.Items, func(s api.SkillResponse) bool { return text(s.Agent) == agent })
}

// GroupSkills drops the rows of agents that are not usable and groups the rest
// in order of first appearance.
func GroupSkills(skills []api.SkillResponse, usable func(string) bool) []SkillGroup {
	var out []SkillGroup
	at := map[string]int{}
	for _, s := range skills {
		if agent := text(s.Agent); agent != "" && !usable(agent) {
			continue
		}
		i, ok := at[s.Name]
		if !ok {
			i = len(out)
			at[s.Name] = i
			out = append(out, SkillGroup{Name: s.Name})
		}
		out[i].Items = append(out[i].Items, s)
	}
	return out
}

// MatchesSkill reports that the search field's query keeps the skill.
func MatchesSkill(g SkillGroup, query string) bool {
	return strings.TrimSpace(query) == "" || logic.SkillMatches(query, g.Name, g.Description())
}

type sourceGroup struct {
	Source string
	Skills []SkillGroup
}

// bySource is the list as it shows: filtered, then grouped by source, the
// sources and the skills in each sorted by name (starred first), and the
// unrecorded ones, of source "", last.
func bySource(d SkillListData) []sourceGroup {
	byKey := map[string][]SkillGroup{}
	for _, g := range d.Groups {
		if g.HeldBy(d.Agent) && MatchesSkill(g, d.Query) {
			byKey[d.Sources[g.Name]] = append(byKey[d.Sources[g.Name]], g)
		}
	}
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	compare := collate.New(language.Und).CompareString // as localeCompare
	slices.SortFunc(keys, func(a, b string) int {
		if (a == "") != (b == "") {
			if a == "" {
				return 1
			}
			return -1
		}
		return compare(a, b)
	})
	out := make([]sourceGroup, 0, len(keys))
	for _, k := range keys {
		skills := byKey[k]
		slices.SortStableFunc(skills, func(a, b SkillGroup) int {
			if x, y := slices.Contains(d.Starred, a.Name), slices.Contains(d.Starred, b.Name); x != y {
				if x {
					return -1
				}
				return 1
			}
			return compare(a.Name, b.Name)
		})
		out = append(out, sourceGroup{Source: k, Skills: skills})
	}
	return out
}

// SkillListData is what a SkillList shows.
type SkillListData struct {
	Groups []SkillGroup
	// Sources is the source the lock records for each skill name.
	Sources map[string]string
	Updates []api.SkillUpdateResponse
	Starred []string
	Query   string
	Agent   string // the agent filter; "" shows all
	// Filtered says that Groups leaves out some already.
	Filtered bool
	// SelectedSource is the source shown beside the list; "" for none.
	SelectedSource string
	// Agents supplies display names and roster order for the count tooltip.
	Agents Agents
}

// SkillList is skills grouped by source, under headers that fold.
type SkillList struct {
	T i18n.Table
	// Data is read, and followed, as the rows are made.
	Data func() SkillListData
	// Selected reports, and follows, that a skill shows as chosen.
	Selected func(name string) bool
	// Checks is what is checked in the multi-select mode.
	Checks *Selection
	// Click chooses a skill among ordered, the ones of its source.
	Click func(name string, ordered []string)
	// Changed is called when a header folds; it must make Data be read again.
	Changed func()
	// OnViewSource and OnManageAgents add their button to each source's header
	// when not nil.
	OnViewSource, OnManageAgents func(source string)
	// OnResolveAuth binds a credential to a source that needs one.
	OnResolveAuth func(name string)

	collapsed map[string]bool
}

type rowKind int

const (
	headerRow rowKind = iota
	skillRow
	footerRow
)

// listRow is one row of the list. It is comparable, so a row is made anew only
// when what it shows changes.
type listRow struct {
	kind   rowKind
	group  string // the source; "" for the unrecorded ones
	name   string // the skill; a header's first
	about  string // its description
	count  int    // skills of a group, or agents of a skill
	agents string // agent names of a skill, one per line
	open   bool
	last   bool
	// selected marks the header of the source shown beside the list.
	selected bool
	update   string // the skill's update status worth a badge
	reason   string // why it cannot be checked, per row or for the whole group
	starred  bool
	edited   bool // and the source has something to replace it with
}

func (r listRow) key() string { return fmt.Sprintf("%d\x00%s\x00%s", r.kind, r.group, r.name) }

// rows flattens the grouped list.
func (l *SkillList) rows() []listRow {
	d := l.Data()
	updates := map[string]api.SkillUpdateResponse{}
	for _, u := range d.Updates {
		updates[u.Name] = u
	}
	var out []listRow
	for _, g := range bySource(d) {
		names := make([]string, len(g.Skills))
		for i, sk := range g.Skills {
			names[i] = sk.Name
		}
		// The header says once what every skill of the group would repeat.
		shared := logic.SharedUncheckableReason(names, updates)
		open := !l.collapsed[g.Source]
		header := listRow{kind: headerRow, group: g.Source, count: len(g.Skills), open: open,
			selected: g.Source != "" && g.Source == d.SelectedSource}
		switch shared.Kind {
		case "auth":
			header.reason, header.name = "auth", names[0]
		case "other":
			header.reason = shared.Reason
		}
		out = append(out, header)
		if !open {
			continue
		}
		for i, sk := range g.Skills {
			r := listRow{kind: skillRow, group: g.Source, name: sk.Name, about: sk.Description(), last: i == len(g.Skills)-1, starred: slices.Contains(d.Starred, sk.Name)}
			if d.Agent == "" {
				r.count = len(sk.Items)
				r.agents = skillAgentNames(sk.Items, d.Agents)
			}
			if u := updates[sk.Name]; shared.Kind == "none" && u.Status != "upToDate" {
				r.update, r.reason, r.edited = u.Status, u.Reason, u.Edited
			}
			out = append(out, r)
		}
		out = append(out, listRow{kind: footerRow, group: g.Source})
	}
	return out
}

// Names are the skills the list shows, top to bottom.
func (l *SkillList) Names() []string {
	var names []string
	for _, r := range l.rows() {
		if r.kind == skillRow {
			names = append(names, r.name)
		}
	}
	return names
}

// Hidden counts the skills of names that the search or a filter leaves out.
func (l *SkillList) Hidden(names []string) int {
	d, n := l.Data(), len(names)
	for _, g := range d.Groups {
		if slices.Contains(names, g.Name) && g.HeldBy(d.Agent) && MatchesSkill(g, d.Query) {
			n--
		}
	}
	return n
}

// Virtual makes the list with a scroll of its own, making only the rows in
// view, under label.
func (l *SkillList) Virtual(label string) ui.Element {
	list := ui.List(l.rows, listRow.key, func(r listRow, row ui.ListRow) {
		inertRule(r, row)
		l.row(r)
	})
	list.Label(label).Style(s.Grow(1), s.Basis(s.Px(0)))
	// An element of a list shows only while the list has no rows.
	list.Children(l.noRows)
	return list.Element
}

// noRows says whether there is nothing at all, or nothing that matches.
func (l *SkillList) noRows() {
	ui.Text(func() string {
		if d := l.Data(); len(d.Groups) == 0 && !d.Filtered && d.Agent == "" && strings.TrimSpace(d.Query) == "" {
			return l.T.T("noSkillsInstalled")
		}
		return l.T.T("noSkillsMatch")
	}).Style(
		s.FontSize(kit.TextSm), s.FixedLineHeight(kit.LineSm), s.TextColor(kit.Muted),
		s.Padding(kit.Space6, kit.Space3), s.TextAlign(s.Center), s.Width(s.Fill),
	)
}

// inertRule keeps the gap under a group out of the keyboard's and a screen
// reader's way: as a row of the list it would be an option with no name.
func inertRule(r listRow, row ui.ListRow) {
	if r.kind == footerRow {
		row.Element().Disabled(true).AccessHidden(true).Style(s.Disabled(s.Opacity(1)))
	}
}

// Inline makes every row in the caller's own scroll.
func (l *SkillList) Inline() {
	ui.For(l.rows, listRow.key, l.row)
}

func (l *SkillList) row(r listRow) {
	switch r.kind {
	case headerRow:
		l.header(r)
	case footerRow:
		ui.Box().Style(s.Width(s.Fill), s.Height(kit.Space2), s.NoShrink(true))
	case skillRow:
		l.item(r)
	}
}

func (l *SkillList) header(r listRow) {
	title := r.group
	if title == "" {
		title = l.T.T("skillsUnrecordedSource")
	}
	view := l.OnViewSource != nil && r.group != ""
	manage := l.OnManageAgents != nil && r.group != ""
	ui.Column().Style(
		s.Width(s.Fill), s.Height(kit.Control+kit.Space1), s.NoShrink(true), s.PaddingX(kit.Space3), s.Align(s.Stretch),
	).Children(func() {
		row := ui.Row().Style(
			// The chevron stands over the icons of the rows, the last button over their counts.
			s.Height(kit.Control), s.PaddingLeft(kit.Space2), s.PaddingRight(kit.Space1), s.Gap(kit.Space1), s.Radius(kit.RadiusField),
			s.Align(s.Center), s.Hover(s.Background(kit.SurfaceSecondary)),
		)
		if r.selected {
			row.Style(s.Background(kit.Default))
		}
		row.Children(func() {
			icon, label := "ChevronRight", l.T.T("expandSourceGroup")
			if r.open {
				icon, label = "ChevronDown", l.T.T("collapseSourceGroup")
			}
			kit.IconButton(icon, 16, 24, kit.Muted, label, func() {
				if l.collapsed == nil {
					l.collapsed = map[string]bool{}
				}
				l.collapsed[r.group] = !l.collapsed[r.group]
				l.Changed()
			}).Style(s.Radius(kit.RadiusSm))
			// The title opens the source where there is a source panel.
			var head ui.Element
			if view {
				head = ui.ButtonBase().Label(title).OnClick(func() { l.OnViewSource(r.group) })
			} else {
				head = ui.Row()
			}
			head.Style(s.Grow(1), s.Basis(s.Px(0)), s.Gap(kit.Space2), s.Align(s.Center), s.Justify(s.Start), s.Overflow(s.Clip)).Children(func() {
				kit.Line(title, kit.TextSm, kit.LineSm, kit.Foreground).Style(s.FontWeight(s.Medium), s.Shrink(1))
				kit.Line(fmt.Sprint(r.count), kit.TextXS, kit.LineXS, kit.Muted).Style(s.NoShrink(true))
			})
			switch r.reason {
			case "":
			case "auth":
				// Words, here and below, would take the room of the source's name.
				kit.IconButton("Key", 16, 32, kit.Warning, l.T.T("credentialBind"), func() {
					if l.OnResolveAuth != nil {
						l.OnResolveAuth(r.name)
					}
				})
			default:
				note := l.T.T("skillGroupAllUncheckable")
				kit.Icon("ExclamationTriangle", 16, kit.Muted).Label(note).Tooltip(note + "\n" + l.T.T(logic.UncheckableTooltipKey(r.reason)))
			}
			if view {
				kit.IconButton("ArrowTopRightOnSquare", 16, 32, kit.Muted, l.T.T("viewSkillSource"), func() { l.OnViewSource(r.group) })
			}
			if manage {
				kit.IconButton("Users", 16, 32, kit.Muted, l.T.T("bulkManageGroupAgents"), func() { l.OnManageAgents(r.group) })
			}
		})
	})
}

func (l *SkillList) item(r listRow) {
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
		item := Entry(r.name, r.about, func() bool { return l.Selected(r.name) }, Choice{In: l.Checks, Key: r.name}, click, func() {
			kit.Monogram(kit.HueSkill, r.name, 32)
		}, func() {
			if r.starred {
				kit.Icon("Star", 12, kit.Warning)
			}
			if r.edited {
				EditedMark(l.T)
			}
			StatusBadge(l.T, r.update, r.reason)
			l.agentCount(r)
		})
		// The row goes by its name alone, so the mark is told besides.
		if r.edited {
			item.Description(l.T.T("guardEditedTooltip"))
		}
	})
}

// EditedMark says before anything is pressed that an update would replace the
// user's edits (native app only).
func EditedMark(t i18n.Table) {
	kit.Icon("PencilSquare", 16, kit.Muted).Label(t.T("guardEditedMark")).Tooltip(t.T("guardEditedTooltip"))
}

// skillAgentNames lists the agent display names of items in the roster's order,
// one per line, matching what the count counts.
func skillAgentNames(items []api.SkillResponse, a Agents) string {
	var ids []string
	for _, it := range items {
		if id := text(it.Agent); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	roster := make([]string, len(a.Info))
	for i, x := range a.Info {
		roster[i] = x.ID
	}
	ids = logic.SortAgents(ids, roster)
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = a.Name(id)
	}
	return strings.Join(names, "\n")
}

func (l *SkillList) agentCount(r listRow) {
	if r.count <= 0 {
		return
	}
	tip := l.T.T("skillInstalledAgentCount", "count", r.count)
	if r.agents != "" {
		tip += "\n" + r.agents
	}
	kit.Line(fmt.Sprint(r.count), kit.TextXS, kit.LineXS, kit.Muted).Tooltip(tip)
}

// StatusBadge is SkillStatusBadge: only what the user can act on shows.
func StatusBadge(t i18n.Table, status, reason string) {
	var icon, label, tip string
	color := kit.WarningSoftForeground
	switch status {
	case "updateAvailable":
		icon, label = "ArrowPath", t.T("skillUpdateAvailableBadge")
	case "renamed":
		icon, label = "ExclamationTriangle", t.T("skillRenamedBadge")
	case "uncheckable":
		color = kit.Muted
		icon, label, tip = "QuestionMarkCircle", t.T("skillUncheckable"), t.T(logic.UncheckableTooltipKey(reason))
		if reason == "auth" {
			icon, label, tip = "LockClosed", t.T("skillNeedsCredential"), t.T("skillNeedsCredentialTooltip")
		}
	default:
		return
	}
	chip := kit.Chip(s.Transparent, 16).Style(s.PaddingX(0))
	if tip != "" {
		chip.Tooltip(tip)
	}
	chip.Children(func() {
		kit.Icon(icon, 12, color)
		kit.Line(label, kit.TextXS, kit.LineXS, color).Style(s.FontWeight(s.Medium))
	})
}
