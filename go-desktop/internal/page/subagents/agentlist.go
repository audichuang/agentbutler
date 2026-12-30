package subagents

// components/agent-list.tsx.

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

type status int

const (
	idle status = iota
	pending
	succeeded
	refused
)

type agentState struct {
	status status
	action string // "add" or "remove"
	err    string
}

type states = *ui.Signal[map[string]agentState]

func newStates() states { return ui.NewSignalFunc[map[string]agentState](nil, nil) }

// all gives each of ids the same state.
func all(ids []string, state agentState) map[string]agentState {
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
		state := agentState{status: succeeded, action: action}
		if !r.Success {
			state.status = refused
			if r.Error != nil {
				state.err = *r.Error
			}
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
	// "alreadyAdded" or "unconfigured". It is followed.
	diff func(id string) string
	// locked reports a row that cannot be changed, followed; may be nil.
	locked   func(id string) bool
	disabled func() bool
	name     string // of the group, for assistive technology
	empty    string
}

// mark draws a result's icon as a picture of its own, not with kit.Icon, to
// work around MyGo beta.15: a disabled row paints into a cached layer, an icon
// drawn for the first time sits in room of the glyph atlas that the next frame
// hands out again, and the layer then showed whatever came after it there.
func mark(icon string, color s.Color, label string) {
	ui.Image(kit.SVG(icon)).Label(label).Style(
		s.Width(14), s.Height(14), s.TextColor(color), s.NoShrink(true), s.AlignSelf(s.Start),
	)
}

func (v *view) agentList(l agentList) {
	t := v.e.T
	if len(l.agents) == 0 {
		kit.Text(l.empty, kit.TextSm, kit.LineSm, kit.Muted)
		return
	}
	ui.Column().Style(
		s.Gap(kit.Space2), s.Align(s.Stretch), s.NoShrink(true),
	).Role(ui.RoleGroup).Label(l.name).Children(func() {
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
					type under struct {
						state agentState
						diff  string
					}
					// React names these marks with keys no language has ("processing",
					// "success", "failed"); these say the same with ones there are.
					state = ui.Column().Style(s.Align(s.Stretch))
					state.Children(func() {
						kit.DynamicOn(func() under { return under{l.states.Get()[a.ID], l.diff(a.ID)} }, func(u under) {
							ui.Column().Style(s.Gap(kit.Space1), s.Align(s.Stretch)).Children(func() {
								switch u.state.status {
								case pending:
									kit.Spin(kit.Icon("ArrowPath", 16, kit.Muted), time.Second).Label(t.T("applying")).Style(s.AlignSelf(s.Start))
								case succeeded:
									mark("CheckCircle", kit.Success, t.T("done"))
								case refused:
									act := u.state.action
									if act == "" {
										switch u.diff {
										case "adding":
											act = "add"
										case "removing":
											act = "remove"
										}
									}
									iconLabel, msg := t.T("unknownError"), u.state.err
									switch act {
									case "add":
										iconLabel = t.T("agentAddFailed")
										if u.state.err != "" {
											msg = t.T("agentAddFailedReason", "reason", u.state.err)
										} else {
											msg = iconLabel
										}
									case "remove":
										iconLabel = t.T("agentRemoveFailed")
										if u.state.err != "" {
											msg = t.T("agentRemoveFailedReason", "reason", u.state.err)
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
									text, color := t.T(u.diff), kit.Muted //keys: adding removing alreadyAdded unconfigured
									switch u.diff {
									case "adding":
										text, color = "+ "+text, kit.Success
									case "removing":
										text, color = "− "+text, kit.Danger
									}
									kit.Text(text, kit.TextXS, kit.LineXS, color).Style(faded)
								}
							})
						})
					})
				})
			})
			row.DescribedBy(state)
			row.Disabled(func() bool { return l.disabled() || locked() })
			row.OnChange(func() {
				ids := slices.DeleteFunc(slices.Clone(l.selected()), func(id string) bool { return id == a.ID })
				if checked.Peek() {
					ids = append(ids, a.ID)
				}
				l.change(ids)
			})
		}
	})
}
