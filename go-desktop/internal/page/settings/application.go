package settings

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/onboarding"
)

func (v *view) application() {
	t := v.e.T
	replay := func(label string, start func(*page.Env)) {
		kit.Button(kit.Secondary, kit.ButtonSm, "", label, func() { start(v.e) })
	}
	card().Children(func() {
		setting(t.T("appName"), cmp.Or(v.h.Name(), "AgentButler"), nil)
		setting(t.T("version"), cmp.Or(v.h.Version(), t.T("notAvailable")), nil)
		v.updates()
		v.autostart()
		v.schedule()
		setting(t.T("onboarding"), t.T("onboardingDescription"), func() {
			ui.Row().Style(s.Gap(kit.Space2)).Children(func() {
				replay(t.T("showWelcome"), onboarding.ShowWelcome)
				replay(t.T("replayAppTour"), onboarding.StartProductTour)
				replay(t.T("replayProjectTour"), onboarding.StartProjectTour)
			})
		})
		v.hints()
	})
	v.network()
}

// hints turns the hints above the skill list off, and on again with those
// dismissed one by one.
func (v *view) hints() {
	t := v.e.T
	var now logic.Hints
	_, _ = v.e.Store.Get(logic.HintsKey, &now)
	setting(t.T("hintsHeading"), t.T("hintsDescription"), func() {
		on := ui.NewSignal(!now.Off)
		toggle := kit.Switch(on, "").Label(t.T("hintsHeading"))
		toggle.Style(s.AlignSelf(s.Center))
		toggle.OnChange(func() {
			wanted := on.Peek()
			if err := v.e.Store.Set(logic.HintsKey, logic.Hints{Off: !wanted}); err != nil {
				on.Set(!wanted)
				v.failure(err.Error())
			}
		})
	})
}

func (v *view) autostart() {
	t := v.e.T
	enabled, supported := v.h.Autostart()
	if !supported {
		return
	}
	setting(t.T("settingsAutostartHeading"), t.T("settingsAutostartDescription"), func() {
		on := ui.NewSignal(enabled)
		toggle := kit.Switch(on, "").Label(t.T("settingsAutostartToggleLabel"))
		toggle.Style(s.AlignSelf(s.Center))
		toggle.OnChange(func() {
			wanted := on.Peek()
			if err := v.h.SetAutostart(wanted); err != nil {
				on.Set(!wanted)
				v.toast(kit.StatusDanger, t.T("settingsAutostartError"), err.Error())
				return
			}
			if wanted {
				v.success(t.T("settingsAutostartEnabled"))
			} else {
				v.success(t.T("settingsAutostartDisabled"))
			}
		})
	})
}
