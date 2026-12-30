package onboarding

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

var wizard = [...]struct {
	mark               page.Mark
	title, description string
}{
	{page.Marks["skills"], "onboardingStepSkillsTitle", "onboardingStepSkillsDescription"},
	{page.Marks["mcp"], "onboardingStepMcpTitle", "onboardingStepMcpDescription"},
	{page.Mark{Icon: "Folder", Hue: kit.Hue{Ink: kit.AccentSoftForeground, Soft: kit.AccentSoft}}, "onboardingStepProjectsTitle", "onboardingStepProjectsDescription"},
}

func (c *controller) welcomeDialog() {
	t := c.e.T
	kit.Modal(c.welcome, kit.ModalOptions{Title: t.T("onboardingWizardTitle"), Width: 896, Close: t.T("menu.close")}, func() {
		ui.Column().Style(s.PaddingBottom(kit.Space2), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
			// The subtitle sits 4px under the heading, which is the dialog's.
			kit.Text(t.T("onboardingWizardSubtitle"), kit.TextSm, kit.LineSm, kit.Muted).Style(s.MarginTop(-kit.Space1))
			ui.Row().Style(s.MarginTop(kit.Space2), s.Gap(kit.Space6), s.Align(s.Stretch)).Children(func() {
				ui.Column().Style(s.Grow(2), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Justify(s.Center), s.Gap(kit.Space2), s.Align(s.Stretch)).Children(func() {
					kit.DynamicOn(c.step.Get, func(current int) {
						for i := range wizard {
							c.stepButton(i, i == current)
						}
					})
				})
				ui.Column().Style(s.Grow(3), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Align(s.Stretch)).Children(func() {
					kit.DynamicOn(c.step.Get, func(current int) {
						ui.Column().Style(
							s.MinHeight(320), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Radius(kit.RadiusCard), s.Background(kit.SurfaceSecondary.Alpha(.6)),
						).Children(func() {
							if current == 2 {
								page.LinksBetween(wizard[current].mark,
									[]page.Mark{page.Marks["skills"], page.Marks["mcp"], page.Marks["subAgents"]},
									[]string{"claude", "codex"}, new(time.Time))
								return
							}
							page.Links(wizard[current].mark, page.KnownAgents, new(time.Time))
						})
					})
				})
			})
		})
	}, func() {
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.Align(s.Stretch)).Children(func() {
			kit.Button(kit.Outline, kit.ButtonMd, "", t.T("onboardingBack"), func() { c.step.Set(max(0, c.step.Peek()-1)) }).
				Disabled(func() bool { return c.step.Get() == 0 })
		})
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.Align(s.Stretch)).Children(func() {
			kit.DynamicOn(func() bool { return c.step.Get() == len(wizard)-1 }, func(last bool) {
				if last {
					// One round is enough: the tours of the app start from the settings.
					kit.Button(kit.Primary, kit.ButtonMd, "", t.T("onboardingGetStarted"), func() { c.welcome.Set(false) })
					return
				}
				kit.Button(kit.Primary, kit.ButtonMd, "", t.T("onboardingNext"), func() { c.step.Set(c.step.Peek() + 1) })
			})
		})
	})
}

func (c *controller) stepButton(i int, chosen bool) {
	t, st := c.e.T, wizard[i]
	title := t.T(st.title) //keys: onboardingStepMcpTitle onboardingStepSkillsTitle onboardingStepProjectsTitle
	b := ui.ButtonBase().Label(title).Style(
		s.Gap(kit.Space3), s.Padding(kit.Space3), s.Radius(kit.RadiusPopover), s.Align(s.Start), s.Justify(s.Start), s.Cursor(s.CursorPointer),
	)
	text, mark, tile := kit.Muted, kit.Muted, kit.Default
	if chosen {
		text, mark, tile = kit.Foreground, kit.AccentForeground, kit.Accent
		b.Style(s.Background(kit.SurfaceSecondary))
	} else {
		b.Style(s.Hover(s.Background(kit.SurfaceSecondary.Alpha(.3))))
	}
	b.OnClick(func() { c.step.Set(i) })
	b.Children(func() {
		ui.Box().Style(
			s.Width(36), s.Height(36), s.Radius(kit.RadiusSm), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(tile),
		).Children(func() { kit.Icon(st.mark.Icon, 20, mark) })
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Gap(kit.Space1), s.Align(s.Stretch)).Children(func() {
			kit.Text(title, kit.TextSm, kit.LineSm, text).Style(s.FontWeight(s.Semibold))
			if chosen {
				kit.Text(t.T(st.description), kit.TextXS, 20, kit.Muted) //keys: onboardingStepMcpDescription onboardingStepSkillsDescription onboardingStepProjectsDescription
			}
		})
	})
}
