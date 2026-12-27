package settings

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// The phases of providers/app-update.tsx.
const (
	updateIdle = iota
	updateChecking
	updateCurrent
	updateAvailable
	updateDownloading
	updateInstalled
	updateFailed
)

type update struct {
	phase, percent int
	version, err   string
}

// flows keeps each window's update beyond its page, so that leaving and coming
// back cannot start a second download. UI thread only.
var flows = map[*page.Env]*update{}

func (v *view) update() *update {
	u := flows[v.e]
	if u == nil {
		u = &update{}
		flows[v.e] = u
	}
	return u
}

// idle reports that a check or a download may start; installed waits for the
// restart alone.
func (u update) idle() bool {
	return u.phase != updateChecking && u.phase != updateDownloading && u.phase != updateInstalled
}

func (v *view) updates() {
	t := v.e.T
	u := v.update()
	kit.DynamicOn(func() update { v.e.Version(); return *u }, func(now update) {
		var line string
		switch now.phase {
		case updateChecking:
			line = t.T("checkingForUpdates")
		case updateCurrent:
			line = t.T("noUpdatesAvailable")
		case updateAvailable:
			line = t.T("updateAvailable", "version", now.version)
		case updateDownloading:
			line = t.T("downloadingUpdate")
			if now.percent >= 0 {
				line = t.T("downloadingUpdatePercent", "percent", now.percent)
			}
		case updateInstalled:
			line = t.T("updateReadyRestart")
		case updateFailed:
			line = t.T("updateError") + ": " + now.err
		default:
			line = t.T("clickToCheckUpdates")
		}
		can := v.h.CanUpdate()
		if !can {
			line = t.T("notAvailable")
		}
		setting(t.T("updates"), line, func() {
			ui.Row().Style(s.Gap(kit.Space2)).Children(func() {
				if now.phase != updateAvailable && now.phase != updateInstalled {
					label := t.T("checkAgain")
					if now.phase == updateIdle {
						label = t.T("checkForUpdates")
					}
					kit.Button(kit.Secondary, kit.ButtonSm, "", label, v.checkUpdate).Disabled(!can || !now.idle())
				}
				switch now.phase {
				case updateAvailable:
					kit.Button(kit.Primary, kit.ButtonSm, "", t.T("downloadAndInstall"), v.installUpdate)
				case updateInstalled:
					kit.Button(kit.Primary, kit.ButtonSm, "", t.T("restartNow"), v.h.Restart)
				}
			})
		})
	})
}

// Offer looks for a newer version now and once a day, and offers it whatever
// page is up. Nothing is said when there is none or the check fails: nobody
// asked. Call it on the UI thread, with the window mounted.
func Offer(e *page.Env, h Host) {
	if !h.CanUpdate() {
		return
	}
	v := &view{e, h}
	go func() {
		for {
			e.Post(v.offer)
			time.Sleep(24 * time.Hour)
		}
	}()
}

func (v *view) offer() {
	t := v.e.T
	u := v.update()
	if u.phase == updateAvailable {
		return // said already
	}
	v.check(func(version string, err error) {
		if err != nil || version == "" {
			*u = update{}
			return
		}
		*u = update{phase: updateAvailable, version: version}
		v.e.Toast(kit.ToastOptions{
			Status: kit.StatusAccent, Title: t.T("updateAvailable", "version", version),
			Action: t.T("downloadAndInstall"), Persist: true,
			OnAction: func() {
				v.e.Go("/settings?tab=application") // which shows the progress
				if u.phase == updateAvailable {
					v.installUpdate()
				}
			},
		})
	})
}

func (v *view) checkUpdate() {
	u := v.update()
	v.check(func(version string, err error) {
		switch {
		case err != nil:
			*u = update{phase: updateFailed, err: err.Error()}
		case version == "":
			*u = update{phase: updateCurrent}
		default:
			*u = update{phase: updateAvailable, version: version}
		}
	})
}

// check asks for a newer version unless the update is busy; done sets the phase.
func (v *view) check(done func(version string, err error)) {
	u := v.update()
	if !u.idle() {
		return
	}
	*u = update{phase: updateChecking}
	v.e.Changed()
	var version string
	v.run(func(context.Context) (err error) {
		version, err = v.h.CheckUpdate()
		return err
	}, func(err error) {
		done(version, err)
		v.e.Changed()
	})
}

func (v *view) installUpdate() {
	t := v.e.T
	u := v.update()
	if !u.idle() {
		return
	}
	*u = update{phase: updateDownloading, percent: -1, version: u.version}
	v.e.Changed()
	v.run(func(context.Context) error {
		return v.h.InstallUpdate(func(percent int) {
			v.e.Post(func() {
				if u.phase == updateDownloading {
					u.percent = percent
				}
			})
		})
	}, func(err error) {
		defer v.e.Changed()
		if err != nil {
			*u = update{phase: updateFailed, version: u.version, err: err.Error()}
			v.failure(t.T("updateError") + ": " + err.Error())
			return
		}
		u.phase = updateInstalled
		// The app's toast, which shows whatever page is up by now.
		v.e.Toast(kit.ToastOptions{
			Status: kit.StatusSuccess, Title: t.T("updateInstalledSuccess"), Description: t.T("restartToUpdate"),
			Action: t.T("restartNow"), OnAction: v.h.Restart, ActionVariant: kit.Tertiary, Persist: true,
		})
	})
}
