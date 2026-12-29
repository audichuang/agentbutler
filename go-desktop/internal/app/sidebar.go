package app

// components/app-sidebar.tsx, connection-switcher.tsx and project-list.tsx.

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/connections"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/project"
)

const sidebarWidth = 240

func (m *Model) sidebar() {
	e := m.env
	open := ui.NewSignal(true)
	adding := ui.NewSignal(false)
	project.CreateDialog(e, adding)
	nav := ui.Column().Role(ui.RoleNavigation).Style(
		s.Width(sidebarWidth), s.NoShrink(true), s.Padding(kit.Space3), s.Align(s.Stretch),
	)
	page.TourAnchor(e, "sidebar", nav).Children(func() {
		connections.For(e).Switcher()

		// Each part is remade only when what it shows changes, or an open
		// menu would close whenever any query answered.
		entries := func() string {
			m.version.Get()
			key := e.Router.Path()
			items, _ := e.Sidebar()
			for _, item := range logic.ResolveSidebarItems(items) {
				if item.Visible {
					key += "\n" + item.ID
				}
			}
			return key
		}
		// Large text or many projects scroll here, so that the last two stay.
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinHeight(s.Px(0)), s.Margin(0, -kit.Space1), s.PaddingX(kit.Space1), s.Align(s.Stretch), s.Overflow(s.Scroll)).Children(func() {
			kit.DynamicOn(entries, func(key string) {
				path, ids, _ := strings.Cut(key, "\n")
				ui.Column().Style(s.Gap(kit.Space1), s.Align(s.Stretch), s.MarginTop(kit.Space2)).Children(func() {
					for _, id := range strings.Split(ids, "\n") {
						i := slices.IndexFunc(logic.SidebarEntries, func(x logic.SidebarEntry) bool { return x.ID == id })
						if i < 0 {
							continue
						}
						item := logic.SidebarEntries[i]
						el := m.navItem(m.t.T(item.LabelKey), page.Marks[id], func() { e.Go(item.Href) }, logic.IsSidebarHrefActive(path, item.Href))
						if item.Tour != "" {
							page.TourAnchor(e, item.Tour, el)
						}
					}
				})
			})

			m.projectList(open, adding)
		})
		m.overview(func() { adding.Set(true) })
		settings := func() bool { return logic.IsSidebarHrefActive(e.Router.Path(), "/settings") }
		kit.DynamicOn(settings, func(active bool) {
			page.TourAnchor(e, "nav-settings", m.navItem(m.t.T("settings"), page.Mark{Icon: "Cog6Tooth", Hue: kit.HuePlain}, func() { e.Go("/settings") }, active))
		})
	})
}

func (m *Model) navItem(label string, of page.Mark, press func(), active bool) ui.Element {
	weight, bg := s.Regular, s.Transparent
	if active {
		weight, bg = s.Medium, kit.Surface
	}
	el := ui.ButtonBase().Style(
		s.Height(32), s.PaddingX(kit.Space3), s.Gap(kit.Space2), s.Radius(kit.RadiusField), s.Background(bg),
		s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Checked(s.Background(kit.Surface), s.TextColor(kit.Foreground)),
	)
	if active {
		el.Style(s.Shadow(kit.SurfaceShadow))
	} else {
		el.Style(s.Hover(s.Background(kit.DefaultHover.Alpha(.6))))
	}
	el.Label(label).Selected(active).OnClick(press).Children(func() {
		kit.Icon(of.Icon, 16, of.Hue.Ink)
		kit.Line(label, kit.TextSm, kit.LineSm, kit.Foreground).Style(s.FontWeight(weight))
	})
	return el
}

func (m *Model) projectList(open, adding *ui.Signal[bool]) {
	e := m.env
	ui.Row().Style(s.MarginTop(kit.Space4), s.Padding(kit.Space2, kit.Space2, kit.Space2, kit.Space3), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
		head := ui.ButtonBase().Style(s.Gap(kit.Space2), s.Height(20), s.Grow(1), s.Align(s.Center), s.Justify(s.Start))
		head.OnClick(func() { open.Set(!open.Peek()) }).Label(m.t.T("projects")).Children(func() {
			kit.Line(m.t.T("projects"), kit.TextXS, kit.LineXS, kit.Muted).
				Style(s.FontWeight(s.Medium))
			kit.DynamicOn(open.Get, func(open bool) {
				if open {
					kit.Icon("ChevronUp", 12, kit.Muted)
				} else {
					kit.Icon("ChevronDown", 12, kit.Muted)
				}
			})
		})
		page.TourAnchor(e, "project-add",
			kit.IconButton("Plus", 16, 24, kit.Muted, m.t.T("addProject"), func() { adding.Set(true) }))
	})
	shown := func() string {
		m.version.Get()
		if !open.Get() {
			return ""
		}
		key := e.Router.Path()
		for _, p := range e.Projects() {
			key += "\n" + p.ID + "\x00" + p.Name
		}
		return key
	}
	kit.DynamicOn(shown, func(key string) {
		if key == "" {
			return
		}
		path, _, _ := strings.Cut(key, "\n")
		ui.Column().Style(s.Gap(kit.Space1), s.Align(s.Stretch)).Children(func() {
			for _, p := range ui.Untrack(e.Projects) {
				m.projectItem(p, path == "/projects/"+p.ID)
			}
		})
	})
}

func (m *Model) projectItem(p logic.Project, active bool) {
	row := ui.Column().Style(s.Align(s.Stretch)).Group()
	row.Children(func() {
		m.navItem(p.Name, page.Mark{Icon: "Folder", Hue: kit.HuePlain}, func() { m.env.Go("/projects/" + p.ID) }, active)
		ui.Box().Style(s.Position(s.Absolute), s.Right(kit.Space1), s.Top(0)).Children(func() {
			dots := ui.ButtonBase().Style(
				s.Width(32), s.Height(32), s.Radius(16), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
				s.Hover(s.Background(kit.Default)), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusVisible(s.Opacity(1)),
			).Label(m.t.T("actions"))
			dots.Children(func() { kit.Icon("EllipsisVertical", 16, kit.Muted) })
			kit.Dropdown(dots, []kit.MenuItem{{Label: m.t.T("remove"), Danger: true, OnClick: func() { m.removeProject(p.ID) }}})
		})
	}).Key(p.ID)
}

func (m *Model) removeProject(id string) {
	e := m.env
	if err := e.Store.RemoveProject(e.Connection, id); err != nil {
		e.Toast(kit.ToastOptions{Status: kit.StatusDanger, Title: err.Error()})
		return
	}
	e.Queries.ProjectsChanged(e.Connection)
}
