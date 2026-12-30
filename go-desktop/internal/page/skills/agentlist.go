package skills

// components/skills-agent-list.tsx and agent-list.tsx.

import (
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// agentState is how the last apply went for one agent; the zero one is none.
type agentState struct {
	pending, done bool
	failed        bool
	action        string // "add" or "remove"
	why           string
}

type states = *ui.Signal[map[string]agentState]

func newStates() states { return ui.NewSignalFunc[map[string]agentState](nil, nil) }

// each gives each of ids the same state.
func each(ids []string, state agentState) map[string]agentState {
	m := make(map[string]agentState, len(ids))
	for _, id := range ids {
		m[id] = state
	}
	return m
}

// results reads a batch answer by agent.
func results(rows []api.OperationResultDto) map[string]agentState {
	m := make(map[string]agentState, len(rows))
	for _, r := range rows {
		action := ""
		switch r.Action {
		case api.OperationActionDtoCopy:
			action = "add"
		case api.OperationActionDtoDelete:
			action = "remove"
		}
		state := agentState{done: r.Success, failed: !r.Success, action: action}
		if !r.Success {
			state.why = deref(r.Error)
		}
		m[r.Agent] = state
	}
	return m
}

type agentList struct {
	agents   []api.AgentInfo
	selected func() []string
	// change is given the checked ids after a press.
	change func(next []string)
	states states
	// diff is the key under a name with no state: "adding", "removing",
	// "installed" or "unconfigured". It is followed.
	diff func(id string) string
	// locked reports a row that cannot be changed, followed; may be nil.
	locked   func(id string) bool
	disabled func() bool
	// coverage names who shares a slot with an agent; nil for the list that
	// does not say.
	coverage logic.Coverage
	name     string // of the group, for assistive technology
	empty    string
}

// mark draws a result's icon as a picture of its own, not with kit.Icon, to
// work around MyGo beta.15: a disabled row paints into a cached layer, where an
// icon drawn for the first time can be overwritten by the next frame.
func mark(icon string, color s.Color, label string) {
	ui.Image(kit.SVG(icon)).Label(label).Style(
		s.Width(14), s.Height(14), s.TextColor(color), s.NoShrink(true), s.AlignSelf(s.Start),
	)
}

func (d *Dialogs) agentList(l agentList) {
	t := d.e.T
	if len(l.agents) == 0 {
		kit.Text(l.empty, kit.TextSm, kit.LineSm, kit.Muted)
		return
	}
	ui.Column().Style(s.Gap(kit.Space2), s.Align(s.Stretch), s.NoShrink(true)).
		Role(ui.RoleGroup).Label(l.name).Children(func() {
		for _, a := range l.agents {
			on := func() bool { return slices.Contains(l.selected(), a.ID) }
			checked := ui.NewSignal(ui.Untrack(on))
			ui.Watch(on, func(now, _ bool) { checked.Set(now) })
			locked := func() bool { return l.locked != nil && l.locked(a.ID) }
			// HeroUI fades a disabled row's text once more.
			faded := s.When(locked, s.Opacity(.5))
			// A check box hides what it holds from assistive technology, so the
			// state under the name is told as its description.
			var state ui.Element
			row := kit.CheckboxRow(checked, a.DisplayName, func() {
				page.AgentIcon(a.ID, a.DisplayName, page.IconSM, false).Style(s.AlignSelf(s.Start))
				ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Gap(kit.Space1), s.Align(s.Stretch)).Children(func() {
					kit.Line(a.DisplayName, kit.TextSm, kit.LineSm, kit.Foreground).Style(s.FontWeight(s.Medium), faded)
					// Only those listed: most agents share the folder, few are here.
					var names []string
					for _, id := range l.coverage[a.ID].SharedWith {
						if j := slices.IndexFunc(l.agents, func(x api.AgentInfo) bool { return x.ID == id }); j >= 0 {
							names = append(names, l.agents[j].DisplayName)
						}
					}
					if len(names) > 0 {
						kit.Text(t.T("sourceSharedAgentGroup")+" · "+strings.Join(names, " / "), kit.TextXS, kit.LineXS, kit.Muted).Style(faded)
					}
					type under struct {
						state agentState
						diff  string
					}
					state = ui.Column().Style(s.Align(s.Stretch))
					state.Children(func() {
						kit.DynamicOn(func() under { return under{l.states.Get()[a.ID], l.diff(a.ID)} }, func(u under) {
							ui.Column().Style(s.Gap(kit.Space1), s.Align(s.Stretch)).Children(func() {
								// React names these marks with keys no language has
								// ("processing", "success", "failed").
								switch {
								case u.state.pending:
									kit.Spin(kit.Icon("ArrowPath", 16, kit.Muted), time.Second).Label(t.T("applying")).Style(s.AlignSelf(s.Start))
								case u.state.done:
									mark("CheckCircle", kit.Success, t.T("done"))
								case u.state.failed:
									act := u.state.action
									if act == "" {
										switch u.diff {
										case "adding":
											act = "add"
										case "removing":
											act = "remove"
										}
									}
									iconLabel, msg := t.T("unknownError"), u.state.why
									switch act {
									case "add":
										iconLabel = t.T("agentAddFailed")
										if u.state.why != "" {
											msg = t.T("agentAddFailedReason", "reason", u.state.why)
										} else {
											msg = iconLabel
										}
									case "remove":
										iconLabel = t.T("agentRemoveFailed")
										if u.state.why != "" {
											msg = t.T("agentRemoveFailedReason", "reason", u.state.why)
										} else {
											msg = iconLabel
										}
									}
									ui.Row().Style(s.Gap(kit.Space1), s.Align(s.Start)).Children(func() {
										mark("XCircle", kit.Danger, iconLabel)
										if msg != "" {
											kit.Text(msg, kit.TextXS, kit.LineXS, kit.DangerSoftForeground).
												Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0))).Role(ui.RoleAlert).Label(msg)
										}
									})
								default:
									text, color := "", kit.Muted
									switch u.diff {
									case "adding":
										text, color = "+ "+t.T("adding"), kit.Success
									case "removing":
										text, color = "− "+t.T("removing"), kit.Danger
									case "installed":
										text = t.T("alreadyAdded")
									case "unconfigured":
										text = t.T("unconfigured")
									}
									if text != "" {
										kit.Text(text, kit.TextXS, kit.LineXS, color).Style(faded)
									}
								}
							})
						})
					})
				})
			})
			row.DescribedBy(state)
			row.Disabled(func() bool { return l.disabled() || locked() })
			row.OnChange(func() {
				next := slices.DeleteFunc(slices.Clone(l.selected()), func(id string) bool { return id == a.ID })
				if checked.Peek() {
					next = append(next, a.ID)
				}
				l.change(next)
				// A shared slot may answer otherwise than the press asked.
				checked.Set(ui.Untrack(on))
			})
		}
	})
}
