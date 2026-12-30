package page

// The pieces several pages show: list-search-header, resource-section-header,
// agent-icons, agent-selector, scope-control, project-selector,
// result-status-item and multi-select-floating-bar.

import (
	"embed"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/i18n"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
)

// SearchHeader is the search field over a list, and the list's actions.
func SearchHeader(query *ui.Signal[string], label string, actions func()) {
	ui.Row().Style(s.Padding(kit.Space3, kit.Space4, kit.Space3, kit.Space3), s.Gap(kit.Space2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		kit.SearchField(query, label)
		ui.Row().Style(s.Gap(kit.Space1)).Children(actions)
	})
}

// SectionHeader titles one kind of resource in a list.
func SectionHeader(h kit.Hue, icon, title string, count int) {
	ui.Row().Style(
		s.Padding(kit.Space2, kit.Space6), s.Gap(kit.Space2), s.Align(s.Center), s.NoShrink(true), s.Background(kit.Background),
	).Children(func() {
		kit.Icon(icon, 16, h.Ink)
		kit.Line(title, kit.TextSm, kit.LineSm, kit.Foreground).
			Style(s.FontWeight(s.Semibold), s.Grow(1), s.Basis(s.Px(0))).Role(ui.RoleHeading)
		if count > 0 {
			kit.Line(fmt.Sprint(count), kit.TextXS, kit.LineXS, kit.Muted)
		}
	})
}

// ListItem is a row of a list, filled while selected, which it follows.
func ListItem(label string, selected func() bool, click func(), body func()) ui.Element {
	return listItem(label, selected, selected, click, body)
}

// listItem is ListItem telling a screen reader checked in place of selected.
func listItem(label string, selected, checked func() bool, click func(), body func()) ui.Element {
	item := ui.ButtonBase().Style(
		s.Height(kit.Control), s.PaddingX(kit.Space3), s.Gap(kit.Space2), s.Radius(kit.RadiusField), s.Align(s.Center), s.Justify(s.Start),
		s.Hover(s.Background(kit.SurfaceSecondary)), s.Cursor(s.CursorPointer), s.NoShrink(true), s.TextColor(kit.Foreground),
		s.When(selected, s.Background(kit.Default), s.Hover(s.Background(kit.Default))),
	)
	item.Label(label).Checked(checked).OnClick(click).Children(body)
	return item
}

// Mark is how an entry of the sidebar looks wherever it is named.
type Mark struct {
	Icon string
	Hue  kit.Hue
}

// Marks has the entries by their id.
var Marks = map[string]Mark{
	"mcp": {"Server", kit.HueMCP}, "skills": {"BookOpen", kit.HueSkill},
	"skillsSh": {"SquaresPlus", kit.HueMarket}, "subAgents": {"CpuChip", kit.HueSubAgent}, "plugins": {"PuzzlePiece", kit.HuePlugin},
}

// Choice is what a row is in the multi-select mode of its list. The zero Choice
// is a row the mode passes over.
type Choice struct {
	In  *Selection
	Key string
	// Fixed is a row that cannot be chosen, its box off.
	Fixed bool
}

func (c Choice) on() bool { return c.In != nil && c.In.On() }

func (c Choice) checked() bool { return !c.Fixed && c.In.Has(c.Key) }

// Entry is a ListItem of two lines, a name over what it is about, between what
// leads it and what ends it. selected means that the page shows it beside the
// list; in the multi-select mode a check box in the place of lead says whether
// it is chosen, and so does the row to a screen reader.
func Entry(name, about string, selected func() bool, choice Choice, click, lead, trail func()) ui.Element {
	return entry(name, func() { aboutLine(about) }, selected, choice, click, lead, trail)
}

// aboutLine is one line, however the description is laid out.
func aboutLine(about string) {
	if about = strings.Join(strings.Fields(about), " "); about != "" {
		kit.Line(about, kit.TextXS, kit.LineXS, kit.Muted).TooltipTruncated()
	}
}

func entry(name string, below func(), selected func() bool, choice Choice, click, lead, trail func()) ui.Element {
	checked := func() bool {
		if choice.on() {
			return choice.checked()
		}
		return selected()
	}
	return listItem(name, selected, checked, click, func() {
		kit.DynamicOn(choice.on, func(on bool) {
			if !on {
				lead()
				return
			}
			ui.Box().Style(s.Width(kit.Control), s.Height(kit.Control), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				kit.CheckMark(choice.checked).Disabled(choice.Fixed)
			})
		})
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Align(s.Stretch)).Children(func() {
			kit.Line(name, kit.TextSm, kit.LineSm, kit.Foreground).Style(s.FontWeight(s.Medium)).TooltipTruncated()
			below()
		})
		trail()
	}).Style(s.Height(kit.Row), s.PaddingX(kit.Space2), s.Gap(kit.Space3)).
		AccessDisabled(func() bool { return choice.Fixed && choice.on() })
}

// DetailHead is the name of what a page shows beside its tile, what is said
// under it, and at the end of its line the actions on all of it, the removal
// last.
func DetailHead(tile func(), name string, below, actions func()) {
	ui.Row().Style(s.Gap(kit.Space4), s.Align(s.Start)).Children(func() {
		tile()
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Gap(kit.Space1), s.Align(s.Start)).Children(func() {
			kit.Text(name, kit.TextHero, kit.LineHero, kit.Foreground).Style(s.FontWeight(s.Semibold)).
				Role(ui.RoleHeading).Level(2).Selectable()
			if below != nil {
				below()
			}
		})
		ui.Row().Style(s.Gap(kit.Space1), s.Align(s.Center), s.NoShrink(true)).Children(actions)
	})
}

// DetailButtons are what a detail is mostly opened for, the main one first.
func DetailButtons(body func()) {
	ui.Row().Style(s.Wrap(true), s.Gap(kit.Space2), s.PaddingTop(kit.Space3)).Children(body)
}

//go:embed icons
var agentIcons embed.FS

var parsed sync.Map

// agentSVG is the mark of an agent, nil when the app ships none.
func agentSVG(id string) *ui.SVG {
	if v, ok := parsed.Load(id); ok {
		return v.(*ui.SVG)
	}
	var svg *ui.SVG
	for _, name := range []string{id, strings.ReplaceAll(id, "-", "_")} {
		if b, err := agentIcons.ReadFile("icons/" + name + ".svg"); err == nil {
			svg = ui.MustParseSVG(b) // embedded at build time
			break
		}
	}
	parsed.Store(id, svg)
	return svg
}

// Sizes of an AgentIcon: its box and the mark inside.
const (
	IconXS = 20
	IconSM = 32
	IconLG = 48
)

// AgentIcon is an agent's mark in a square of IconXS, IconSM or IconLG,
// framed with outline. An agent without a mark shows its initial.
func AgentIcon(id, name string, size float32, outline bool) ui.Element {
	svg := agentSVG(id)
	mark := map[float32]float32{IconXS: 14, IconSM: 20, IconLG: 32}[size]
	box := ui.Box().Style(
		s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(kit.RadiusSm), s.Align(s.Center), s.Justify(s.Center),
	).Role(ui.RoleImage).Label(name)
	if outline {
		box.Style(s.BorderWidth(1), s.BorderColor(kit.Border), s.Background(kit.SurfaceSecondary))
	}
	box.Children(func() {
		if svg == nil {
			first, _ := utf8.DecodeRuneInString(name)
			kit.Line(strings.ToUpper(string(first)), kit.TextXS, kit.LineXS, kit.Foreground).Style(s.FontWeight(s.Medium))
			return
		}
		ui.Icon(svg).Style(s.Width(mark), s.Height(mark), s.TextColor(kit.Foreground))
	})
	return box
}

// AgentIcons is the marks of the usable agents among ids, three at most
// and the number of the others.
func AgentIcons(a Agents, ids []string) {
	var shown, roster []string
	for _, x := range a.Info {
		roster = append(roster, x.ID)
	}
	for _, id := range ids {
		if a.Usable(id) && !slices.Contains(shown, id) {
			shown = append(shown, id)
		}
	}
	if len(shown) == 0 {
		return
	}
	shown = logic.SortAgents(shown, roster)
	ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
		for _, id := range shown[:min(3, len(shown))] {
			AgentIcon(id, a.Name(id), IconXS, false).Tooltip(a.Name(id))
		}
		if n := len(shown) - 3; n > 0 {
			kit.Line(fmt.Sprintf("+%d", n), kit.TextXS, kit.LineXS, kit.Muted)
		}
	})
}

// AgentSelectorOptions are what an AgentSelector shows besides the agents.
type AgentSelectorOptions struct {
	Label string
	// Empty, "" for "no agents available", and EmptyHelp stand in for the tags
	// when there are no agents.
	Empty, EmptyHelp string
	// MarkSelected puts a plus after each chosen name.
	MarkSelected bool
	// Secondary is for tags on a card.
	Secondary bool
	// Error says why the choice is not accepted.
	Error string
}

// AgentSelector chooses any number of agents from a group of tags.
func AgentSelector(t i18n.Table, agents []api.AgentInfo, selected *ui.Signal[[]string], o AgentSelectorOptions) {
	ui.Column().Style(s.Gap(kit.Space2), s.Align(s.Stretch)).Children(func() {
		if o.Label != "" {
			kit.Label(o.Label)
		}
		if len(agents) == 0 {
			empty := o.Empty
			if empty == "" {
				empty = t.T("noAgentsAvailable")
			}
			kit.Text(empty, kit.TextSm, kit.LineSm, kit.Muted).Style(s.FontWeight(s.Medium))
			if o.EmptyHelp != "" {
				kit.Text(o.EmptyHelp, kit.TextXS, kit.LineXS, kit.Muted)
			}
			return
		}
		options := make([]kit.Option, len(agents))
		for i, a := range agents {
			options[i] = kit.Option{ID: a.ID, Label: a.DisplayName}
			if o.MarkSelected {
				options[i].Content = func() {
					on := func() bool { return slices.Contains(selected.Get(), a.ID) }
					kit.Line(a.DisplayName, kit.TextXS, kit.LineXS, kit.DefaultForeground).Style(
						s.FontWeight(s.Medium), s.Shrink(1), s.MinWidth(s.Px(0)),
						s.TextColor(func() s.Color {
							if on() {
								return kit.AccentForeground
							}
							return kit.DefaultForeground
						}),
					).Tooltip(a.DisplayName)
					kit.PickMark(on)
				}
			}
		}
		kit.TagGroup(o.Label, options, selected, true, !o.Secondary, o.Error != "")
		if o.Error != "" {
			kit.ErrorText(o.Error)
		}
	})
}

// ScopeControl chooses between the global scope and one of the projects. grow
// is its share of the row. onChange gets "global" or "project" and the path.
func ScopeControl(t i18n.Table, projects []logic.Project, scope logic.PageScope, grow float32, onChange func(scope, path string)) {
	global := t.T("scopeSwitchGlobal")
	value, chosen := global, ""
	if scope.Scope == "project" {
		value = t.T("scopeSwitchProject")
		if scope.ProjectPath != nil {
			chosen = *scope.ProjectPath
			if i := slices.IndexFunc(projects, func(p logic.Project) bool { return p.Path == chosen }); i >= 0 {
				value = projects[i].Name
			}
		}
	}
	kit.Select("", value, t.T("scope"), grow, func(menu *ui.Menu) {
		menu.Item(global).Checked(scope.Scope != "project").OnClick(func() { onChange("global", "") })
		for _, p := range projects {
			menu.Item(p.Name).Checked(p.Path == chosen).OnClick(func() { onChange("project", p.Path) })
		}
	})
}

// ProjectSelector chooses a project by id, "" for none yet.
func ProjectSelector(t i18n.Table, projects []logic.Project, selected *ui.Signal[string]) ui.Element {
	const none = "empty"
	ids := make([]string, len(projects))
	for i, p := range projects {
		ids[i] = p.ID
	}
	if len(ids) == 0 {
		ids = []string{none}
	}
	return kit.SelectBox(selected, ids, kit.SelectOptions{
		Secondary: true, NoMark: true, Placeholder: t.T("selectProject"),
		Name: func(id string) string {
			if i := slices.IndexFunc(projects, func(p logic.Project) bool { return p.ID == id }); i >= 0 {
				return projects[i].Name
			}
			return t.T("noProjects")
		},
		Disabled: func(id string) bool { return id == none && len(projects) == 0 },
	})
}

// ResultStatus is one line of an operation over several targets; status is
// "pending", "success" or "error", whose reason replaces statusText.
func ResultStatus(name, status, statusText, reason string) {
	ui.Row().Style(s.Padding(kit.Space3), s.Gap(kit.Space2), s.Align(s.Start), s.Radius(kit.RadiusSm), s.Background(kit.SurfaceSecondary)).Children(func() {
		top := s.MarginTop(kit.Nudge)
		switch status {
		case "pending":
			kit.Spin(kit.Icon("ArrowPath", 16, kit.Muted).Style(top), time.Second)
		case "success":
			kit.Icon("CheckCircle", 16, kit.Success).Style(top)
		case "error":
			kit.Icon("XCircle", 16, kit.Danger).Style(top)
		}
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0))).Children(func() {
			kit.Text(name, kit.TextSm, kit.LineSm, kit.Foreground).Style(s.FontWeight(s.Medium))
			if reason != "" {
				kit.Text(reason, kit.TextXS, kit.LineXS, kit.Muted).Role(ui.RoleAlert).Label(reason)
				return
			}
			kit.Text(statusText, kit.TextXS, kit.LineXS, kit.Muted)
		})
	})
}

// Selection is what is checked in a list, and its multi-select mode
// (use-multi-select.ts). Outside the mode a click shows one thing, which is the
// page's to know, and nothing is checked.
type Selection struct {
	keys  *ui.Signal[[]string]
	multi logic.MultiSelect
	mode  *selectMode
}

type selectMode struct {
	on    *ui.Signal[bool]
	lists []*Selection
}

// NewSelection returns an empty selection, out of the mode.
func NewSelection() *Selection {
	return (&Selection{mode: &selectMode{on: ui.NewSignal(false)}}).Beside()
}

// Beside returns the empty selection of another list in the same mode. With
// several lists only Toggle turns the mode on: keys a click with a modifier
// checked before that wait for it, until a click in another list.
func (l *Selection) Beside() *Selection {
	next := &Selection{keys: ui.NewSignalFunc[[]string](nil, slices.Equal[[]string]), mode: l.mode}
	l.mode.lists = append(l.mode.lists, next)
	return next
}

// On is whether the mode is on, followed.
func (l *Selection) On() bool { return l.mode.on.Get() }

// Keys are the checked ones, followed by what reads them.
func (l *Selection) Keys() []string { return l.keys.Get() }

// Has reports that key is checked.
func (l *Selection) Has(key string) bool { return slices.Contains(l.keys.Get(), key) }

// Toggle turns the mode on or off. What is on show is not checked on the way
// in: a search would hide it, and a removal take it along.
func (l *Selection) Toggle() {
	if l.mode.on.Peek() {
		l.Clear()
		return
	}
	l.mode.on.Set(true)
}

// Clear unchecks everything, which ends the mode.
func (l *Selection) Clear() {
	for _, list := range l.mode.lists {
		list.keys.Set(nil)
	}
	l.mode.on.Set(false)
}

// Click applies a click on key, with the modifiers held, to a list showing
// ordered; shown is the key of it on show, "" for none. grouped keeps what is
// checked in the other groups of the list. Outside the mode single is true and
// chosen what the click left chosen; a second one turns the mode on.
func (l *Selection) Click(key, shown string, ordered []string, mods ui.Modifiers, grouped bool) (chosen []string, single bool) {
	single = !l.mode.on.Peek()
	before := l.keys.Peek()
	if single && len(before) == 0 && shown != "" {
		before = []string{shown}
	}
	reported := before
	if grouped {
		reported = slices.DeleteFunc(slices.Clone(before), func(k string) bool { return !slices.Contains(ordered, k) })
	}
	l.multi.Always = !single
	chosen, _ = l.multi.Click(before, logic.ToggleSelection(reported, key), ordered, mods&ui.Shift != 0, mods&(ui.Super|ui.Ctrl) != 0, grouped)
	if single {
		for _, list := range l.mode.lists {
			list.keys.Set(nil)
		}
		if len(chosen) > 1 {
			l.keys.Set(chosen)
			l.mode.on.Set(len(l.mode.lists) == 1)
		}
		return chosen, true
	}
	l.keys.Set(chosen)
	if !slices.ContainsFunc(l.mode.lists, func(list *Selection) bool { return len(list.keys.Peek()) > 0 }) {
		l.Clear()
	}
	return chosen, false
}

// Button is the toggle of the mode in a list's header.
func (l *Selection) Button(t i18n.Table) {
	kit.DynamicOn(l.On, func(on bool) {
		icon, label, color := "RectangleStack", t.T("multiSelect"), kit.Muted
		if on {
			icon, label, color = "CheckCircle", t.T("doneSelecting"), kit.Accent
		}
		b := kit.IconButton(icon, 16, 32, color, label, l.Toggle)
		if on {
			b.Style(s.Background(kit.AccentSoft))
		}
	})
}

// FloatingBar offers the actions on a selection under the list it follows,
// while count returns more than 0: how many the actions act on. hidden is how
// many of them the search leaves out of the list. A nil action has no button.
func FloatingBar(t i18n.Table, count, hidden func() int, manageAgents, manageTags, remove func()) {
	ui.Show(func() bool { return count() > 0 }, func() {
		kit.FloatingBar(func() string {
			if n := hidden(); n > 0 {
				return t.T("selectedCountHidden", "count", count(), "hidden", n)
			}
			return t.T("selectedCount", "count", count())
		}, func() {
			// name is what a screen reader says, which tells a button from one of
			// the detail with the same text.
			button := func(v kit.Variant, icon, text, name string, click func()) {
				if click != nil {
					kit.Button(v, kit.ButtonSm, icon, text, click).Label(name)
				}
			}
			button(kit.Secondary, "UserGroup", t.T("manageAgents"), t.T("bulkManageMcpAgents"), manageAgents)
			button(kit.Secondary, "Tag", t.T("manageTags"), t.T("manageTags"), manageTags)
			button(kit.Destructive, "Trash", t.T("delete"), t.T("deleteSelected"), remove)
		})
	})
}

// StarButton stars what a detail shows. pop plays where click has just starred it.
func StarButton(starred bool, label string, pop kit.Pop, click func()) {
	icon, color := "StarOutline", kit.Muted
	if starred {
		icon, color = "Star", kit.Warning
	}
	pop.On(ui.Box()).Children(func() { kit.IconButton(icon, 16, 32, color, label, click) })
}

// Reveals says of each masked row of a detail whether the user has shown it. It
// stays while the detail is read anew, and as long as the value is the same.
type Reveals map[string]reveal

type reveal struct {
	value string
	open  *ui.Signal[bool]
}

func (r Reveals) of(id, value string) *ui.Signal[bool] {
	if e, ok := r[id]; !ok || e.value != value {
		r[id] = reveal{value, ui.NewSignal(false).OwnedWrite()}
	}
	return r[id].open
}

// maskedValue is eight fixed dots so that a hidden value tells neither its
// content nor its length.
const maskedValue = "••••••••"

// MaskedRow is a variable or header under its name, hidden until its button is
// pressed. id tells it apart in shown; look is the row's fill and corners.
func MaskedRow(t i18n.Table, shown Reveals, id, name, value string, look ...s.Attr) {
	open := shown.of(id, value)
	ui.Row().Style(s.Padding(kit.Space2, kit.Space3), s.Gap(kit.Space2), s.Align(s.Center)).Style(look...).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Gap(kit.Space1), s.Align(s.Stretch)).Children(func() {
			kit.Text(name, kit.TextXS, kit.LineXS, kit.Muted).Style(s.Font("monospace"))
			kit.DynamicOn(open.Get, func(on bool) {
				if !on {
					kit.Text(maskedValue, kit.TextXS, kit.LineSm, kit.Muted).Style(s.Font("monospace"))
					return
				}
				kit.Text(value, kit.TextXS, kit.LineSm, kit.Foreground).Style(s.Font("monospace")).Selectable()
			})
		})
		either := func(shown, hidden string) func() string {
			return func() string {
				if open.Get() {
					return shown
				}
				return hidden
			}
		}
		kit.IconToggle(either("EyeSlash", "Eye"), 16, 32, kit.Muted, either(t.T("hideValue", "name", name), t.T("showValue", "name", name)),
			func() { open.Set(!open.Peek()) })
	})
}
