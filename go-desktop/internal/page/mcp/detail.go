package mcp

// components/mcp-detail.tsx.

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// agentName is how the detail names an agent: its id capitalized.
func (v *view) agentName(agent *string) string {
	if deref(agent) == "" {
		return v.e.T.T("default")
	}
	return logic.Capitalize(*agent)
}

// revealState keeps per-row reveal signals across background refreshes of the
// same server (whose merge key changes if env or headers change), while
// resetting whenever the user switches servers or leaves the detail view.
type revealState struct {
	server   string
	left     bool
	revealed map[string]*ui.Signal[bool]
}

var (
	revealMu     sync.Mutex
	revealByView = map[*view]*revealState{}
)

func (v *view) revealMap(server string) map[string]*ui.Signal[bool] {
	revealMu.Lock()
	st := revealByView[v]
	if st == nil || st.server != server {
		st = &revealState{server: server, revealed: map[string]*ui.Signal[bool]{}}
		revealByView[v] = st
	}
	st.left = false
	revealMu.Unlock()
	ui.OnCleanup(func() {
		revealMu.Lock()
		st.left = true
		revealMu.Unlock()
		v.e.Post(func() {
			revealMu.Lock()
			if cur := revealByView[v]; cur == st && cur.left {
				delete(revealByView, v)
			}
			revealMu.Unlock()
		})
	})
	return st.revealed
}

func (v *view) detail(key string) {
	t := v.e.T
	c := ui.Current()
	showHeaders, showEnv := ui.NewSignal(false), ui.NewSignal(false)
	copied := ui.NewSignal(0)
	group := func() page.McpGroup {
		g, _ := v.group(key)
		return g
	}
	serverName := ""
	if g := ui.Untrack(group); len(g.Items) > 0 {
		serverName = g.Items[0].Name
	}
	revealed := v.revealMap(serverName)
	revealOf := func(kind, name string) *ui.Signal[bool] {
		id := kind + "\x00" + name
		if revealed[id] == nil {
			revealed[id] = ui.NewSignal(false)
		}
		return revealed[id]
	}
	deleting := v.deleteDialog(group)
	manage := v.newManage(group)
	transfer := v.newTransfer(group)

	star := func() {
		if err := v.e.Queries.ToggleMCPStar(v.e.Store, key); err != nil {
			v.toast(kit.StatusDanger, t.T("favoriteSaveError"), "")
		}
		v.e.Changed()
	}
	copyConfig := func() {
		first := group().Items[0]
		text, err := logic.McpImportJSON(first.Name, first.Transport)
		if err != nil {
			v.toast(kit.StatusDanger, t.T("copyConfigError"), err.Error())
			return
		}
		c.WriteClipboardThen(text, func(err error) {
			if err != nil {
				v.toast(kit.StatusDanger, t.T("copyConfigError"), "")
				return
			}
			v.toast(kit.StatusSuccess, t.T("copyConfigSuccess"), "")
			n := copied.Peek() + 1
			copied.Set(n)
			time.AfterFunc(2*time.Second, func() {
				v.e.Post(func() {
					if copied.Peek() == n {
						copied.Set(0)
					}
				})
			})
		})
	}

	// Everything the card shows: it is made anew when any of it changes, and
	// left alone by the refetches that change nothing.
	fingerprint := func() string {
		g := group()
		if len(g.Items) == 0 {
			return ""
		}
		items, _ := json.Marshal(g.Items)
		a := v.e.Agents()
		return fmt.Sprint(string(items), len(v.visible(g)), slices.Contains(v.stars.State().Data, key), copied.Get() > 0, showHeaders.Get(), showEnv.Get(), len(a.Info))
	}
	ui.ScrollView().Style(s.Grow(1), s.Basis(s.Px(0)), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(s.Padding(kit.Space6), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
			kit.DynamicOn(fingerprint, func(state string) {
				if state == "" {
					return
				}
				g := group()
				first := g.Items[0]
				ui.Column().Style(s.Gap(kit.Space8), s.MaxWidth(800), s.Align(s.Stretch)).Children(func() {
					page.DetailHead(func() { page.McpTile(first.Transport, 48) }, first.Name, func() {
						page.DetailButtons(func() {
							icon, label := "ClipboardDocument", t.T("copyConfig")
							if copied.Peek() > 0 {
								icon, label = "CheckCircle", t.T("copied")
							}
							kit.Button(kit.Primary, kit.ButtonMd, "Cog6Tooth", t.T("manageAgents"), manage.show)
							kit.Button(kit.Secondary, kit.ButtonMd, "DocumentDuplicate", t.T("transfer"), transfer.show)
							b := kit.Button(kit.Secondary, kit.ButtonMd, icon, label, copyConfig)
							if copied.Peek() > 0 {
								b.Style(s.TextColor(kit.SuccessSoftForeground))
							}
						})
					}, func() {
						icon, label, color := "StarOutline", t.T("starServer"), kit.Muted
						if slices.Contains(ui.Untrack(v.stars.State).Data, key) {
							icon, label, color = "Star", t.T("unstarServer"), kit.Warning
						}
						kit.IconButton(icon, 16, 32, color, label, star)
						kit.IconButton("Pencil", 16, 32, kit.Muted, t.T("editTooltip"), func() { v.panel.Set(panel{kind: "edit", key: key}) })
						kit.IconButton("Trash", 16, 32, s.Color{}, t.T("deleteTooltip"), deleting).
							Style(s.TextColor(kit.Muted), s.Hover(s.Background(kit.DangerSoft), s.TextColor(kit.DangerSoftForeground)))
					})
					ui.Column().Style(s.Gap(kit.Space8), s.Align(s.Stretch)).Children(func() {
						v.agentChips(g)
						v.transport(g, showHeaders, showEnv, revealOf)
					})
				})
			})
		})
	})
	manage.dialog()
	transfer.dialog()
}

func sectionTitle(text string) ui.Element {
	return kit.Line(text, kit.TextSm, kit.LineSm, kit.Foreground).
		Style(s.FontWeight(s.Semibold)).Role(ui.RoleHeading)
}

// visible are the group's servers of usable agents.
func (v *view) visible(g page.McpGroup) []api.McpResponse {
	a := ui.Untrack(v.e.Agents)
	return slices.DeleteFunc(slices.Clone(g.Items), func(m api.McpResponse) bool {
		return deref(m.Agent) != "" && !a.Usable(*m.Agent)
	})
}

// agentChips is one chip per agent that runs the server.
func (v *view) agentChips(g page.McpGroup) {
	t := v.e.T
	items := v.visible(g)
	if len(items) == 0 {
		return
	}
	by := map[string][]api.McpResponse{}
	var ids []string
	names := map[string]bool{}
	for _, m := range items {
		id := deref(m.Agent)
		if _, ok := by[id]; !ok {
			ids = append(ids, id)
		}
		by[id] = append(by[id], m)
		names[m.Name] = true
	}
	var roster []string
	for _, a := range ui.Untrack(v.e.Agents).Info {
		roster = append(roster, a.ID)
	}
	ui.Column().Style(s.Gap(kit.Space3), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Gap(kit.Space2), s.Align(s.Center)).Children(func() {
			sectionTitle(t.T("agents"))
			if len(names) > 1 {
				kit.Text(t.T("mcpAliasSummary", "nameCount", len(names), "agentCount", len(ids)), kit.TextXS, kit.LineXS, kit.Muted)
			}
		})
		ui.Row().Style(s.Gap(kit.Space2), s.Wrap(true)).Children(func() {
			for _, id := range logic.SortAgents(ids, roster) {
				items := by[id]
				label := v.agentName(items[0].Agent)
				off := !slices.ContainsFunc(items, func(m api.McpResponse) bool { return m.Enabled })
				chip := kit.Chip(kit.DefaultSoft, 32)
				chip.Style(s.PaddingLeft(kit.Space1), s.PaddingRight(kit.Space3), s.Gap(kit.Space1))
				chip.Children(func() {
					page.AgentIcon(id, label, page.IconSM, false)
					kit.Line(label, kit.TextXS, kit.LineXS, kit.DefaultForeground).Style(s.FontWeight(s.Medium))
					if len(items) > 1 {
						kit.Text(fmt.Sprintf("(%d)", len(items)), kit.TextXS, kit.LineXS, kit.Muted)
					}
					if off {
						kit.Text("("+t.T("disabled")+")", kit.TextXS, kit.LineXS, kit.WarningSoftForeground)
					}
				})
				if len(items) > 1 {
					all := make([]string, len(items))
					for i, m := range items {
						all[i] = m.Name
					}
					chip.Tooltip(strings.Join(all, ", "))
				}
			}
		})
	})
}

func transportName(kind string) string {
	if kind == "streamable_http" {
		return "Streamable HTTP"
	}
	return kind
}

// labeled is a value under its label, as React's CodeBlock and MetaRow draw it.
func labeled(label string, value func()) {
	ui.Column().Style(s.Gap(kit.Space2), s.Align(s.Stretch)).Children(func() {
		kit.Line(label, kit.TextXS, kit.LineXS, kit.Muted).Style(s.FontWeight(s.Medium))
		value()
	})
}

// code is monospace text in a filled box.
func code(value string) {
	ui.Column().Style(s.PaddingX(kit.Space3), s.PaddingY(kit.Space2), s.Radius(kit.RadiusField), s.Align(s.Stretch), s.Background(kit.SurfaceSecondary)).Children(func() {
		kit.Text(value, kit.TextXS, kit.LineSm, kit.Foreground).Style(s.Font("monospace")).Selectable()
	})
}

// moreButton is the small muted line that shows the rest of a list.
func moreButton(icon, label string, click func()) {
	b := ui.ButtonBase().Label(label).Style(s.AlignSelf(s.Start), s.Gap(kit.Space1), s.Align(s.Center), s.Cursor(s.CursorPointer))
	b.OnClick(click)
	b.Children(func() {
		kit.Icon(icon, 16, kit.Muted)
		kit.Line(label, kit.TextXS, kit.LineXS, kit.Muted)
	})
}

// maskedValue is eight fixed dots so hidden values reveal neither content nor length.
const maskedValue = "••••••••"

func (v *view) transport(g page.McpGroup, showHeaders, showEnv *ui.Signal[bool], revealOf func(kind, name string) *ui.Signal[bool]) {
	t := v.e.T
	first := g.Items[0]
	tr := first.Transport
	ui.Column().Style(s.Gap(kit.Space4), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Gap(kit.Space2), s.Align(s.Center)).Children(func() {
			sectionTitle(t.T("transport"))
			kit.Text("("+transportName(tr.Type)+")", kit.TextXS, kit.LineXS, kit.Muted).Style(s.Font("monospace"))
		})
		if tr.Type == "stdio" {
			labeled(t.T("command"), func() { code(strings.TrimSpace(tr.Command + " " + strings.Join(tr.Args, " "))) })
		} else {
			url := []rune(tr.URL)
			if len(url) > 200 {
				url = append(url[:200], '.', '.', '.')
			}
			labeled(t.T("url"), func() { code(string(url)) })
		}
		timeout := first.Timeout
		if timeout == nil {
			timeout = tr.Timeout
		}
		if timeout != nil && *timeout != 0 {
			labeled(t.T("timeout"), func() {
				kit.Text(t.T("timeoutSeconds", "seconds", *timeout), kit.TextSm, kit.LineSm, kit.Foreground).Selectable()
			})
		}
	})
	values, show, title, kind := tr.Env, showEnv, "envCount", "env"
	if tr.Type != "stdio" {
		values, show, title, kind = tr.Headers, showHeaders, "headersCount", "headers"
	}
	if values == nil || len(*values) == 0 {
		return
	}
	// The map has no order of its own.
	keys := slices.Sorted(maps.Keys(*values))
	ui.Column().Style(s.Gap(kit.Space3), s.Align(s.Stretch)).Children(func() {
		sectionTitle(t.T(title, "count", len(keys))) //keys: envCount headersCount
		shown := keys
		if !show.Peek() {
			shown = keys[:min(2, len(keys))]
		}
		ui.Column().Style(s.Gap(kit.Space2), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Gap(kit.Space2), s.Align(s.Stretch)).Children(func() {
				for _, k := range shown {
					val := (*values)[k]
					open := revealOf(kind, k)
					ui.Row().Style(
						s.PaddingX(kit.Space3), s.PaddingY(kit.Space2), s.Gap(kit.Space2), s.Align(s.Center), s.Radius(kit.RadiusField),
						s.Background(kit.SurfaceSecondary),
					).Children(func() {
						ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Gap(kit.Space1), s.Align(s.Stretch)).Children(func() {
							kit.Text(k, kit.TextXS, kit.LineXS, kit.Muted).Style(s.Font("monospace"))
							kit.DynamicOn(open.Get, func(on bool) {
								if !on {
									kit.Text(maskedValue, kit.TextXS, kit.LineSm, kit.Muted).Style(s.Font("monospace"))
									return
								}
								kit.Text(val, kit.TextXS, kit.LineSm, kit.Foreground).Style(s.Font("monospace")).Selectable()
							})
						})
						label := func() string {
							if open.Get() {
								return t.T("hideValue", "name", k)
							}
							return t.T("showValue", "name", k)
						}
						b := ui.ButtonBase().Style(
							s.Width(kit.Control), s.Height(kit.Control), s.Radius(kit.RadiusSm), s.NoShrink(true),
							s.Hover(s.Background(kit.Default)), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center),
						).Label(label).Tooltip(label).TooltipPlacement(ui.Placement{Side: ui.SideTop, Offset: 3}).
							OnClick(func() { open.Set(!open.Peek()) })
						b.Children(func() {
							ui.Icon(func() *ui.SVG {
								if open.Get() {
									return kit.SVG("EyeSlash")
								}
								return kit.SVG("Eye")
							}).Style(s.Width(kit.Space4), s.Height(kit.Space4), s.TextColor(kit.Muted), s.NoShrink(true))
						})
					})
				}
			})
			if len(keys) > 2 {
				icon, label := "ChevronDown", t.T("showMore", "count", len(keys)-2)
				if show.Peek() {
					icon, label = "ChevronUp", t.T("showLess")
				}
				moreButton(icon, label, func() { show.Set(!show.Peek()) })
			}
		})
	})
}

// deleteDialog makes the confirmation and returns what opens it.
func (v *view) deleteDialog(group func() page.McpGroup) (show func()) {
	t := v.e.T
	open, pending := ui.NewSignal(false), ui.NewSignal(false)
	var target page.McpGroup
	remove := func() {
		items, client := target.Items, v.e.API
		pending.Set(true)
		var mu sync.Mutex
		var failed []string
		v.run(func(ctx context.Context) {
			var wg sync.WaitGroup
			for _, item := range items {
				var agents []string
				for _, other := range items {
					if deref(other.Agent) != "" {
						agents = append(agents, *other.Agent)
					}
				}
				wg.Go(func() {
					agent := orDefault(item.Agent, "default")
					if err := client.DeleteMcp(ctx, item.Name, agent, v.scope, v.root, agents); err != nil {
						mu.Lock()
						defer mu.Unlock()
						failed = append(failed, agent+": "+v.why(err))
					}
				})
			}
			wg.Wait()
		}, func() {
			pending.Set(false)
			if len(failed) > 0 {
				slices.Sort(failed)
				v.toast(kit.StatusDanger, t.T("deleteMcpError"), strings.Join(failed, "\n"))
				return
			}
			open.Set(false)
			v.toast(kit.StatusSuccess, t.T("deleteMcpSuccess"), "")
		})
	}
	kit.WarnModal(open, kit.ModalOptions{Title: t.T("deleteMcpServer"), Close: t.T("menu.close")}, func() {
		items := target.Items
		if len(items) == 0 {
			return
		}
		text := t.T("deleteMcpServerConfirm", "name", items[0].Name)
		if len(items) > 1 {
			names := make([]string, len(items))
			for i, m := range items {
				names[i] = v.agentName(m.Agent)
			}
			text = t.T("deleteMcpMultipleConfirm", "name", items[0].Name, "count", len(items), "agents", strings.Join(names, ", "))
		}
		ui.Text(text)
	}, func() {
		kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("cancel"), func() { open.Set(false) }).Disabled(pending.Get)
		kit.PendingButton(kit.Destructive, kit.ButtonMd, "", t.T("deleteMcpServer"), pending.Get, remove).Style(s.MinWidth(120))
	})
	return func() {
		target = group()
		open.Set(true)
	}
}

func orDefault(p *string, fallback string) string {
	if p == nil {
		return fallback
	}
	return *p
}
