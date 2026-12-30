package onboarding

import (
	"image"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/i18n"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
	"github.com/audichuang/agentbutler/go-desktop/internal/store"
	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

type harness struct {
	*ui.Tester
	Env *page.Env
}

// settle lets reads answer and the waits for anchors run out their steps.
func (h *harness) settle() {
	for range 25 {
		h.Advance(80 * time.Millisecond)
		time.Sleep(4 * time.Millisecond)
	}
}

// open shows the onboarding over the parts of the frame its tours point at.
// Like the frame, it stays while the location changes.
func open(t *testing.T, seen bool, absent ...string) *harness {
	t.Helper()
	server := httptest.NewServer(stub.New(stub.Options{}))
	t.Cleanup(server.Close)
	prefs := store.Open(filepath.Join(t.TempDir(), "store.json"))
	if err := prefs.Migrate(); err != nil {
		t.Fatal(err)
	}
	if seen {
		if err := prefs.SaveOnboardingProgress(logic.OnboardingProgress{HasSeenWelcome: true}); err != nil {
			t.Fatal(err)
		}
	}
	env := page.NewEnv(i18n.Load("zh-Hant"), api.New(server.URL+"/api/v1"), prefs)
	tt := ui.NewTester(func() {
		kit.Themes(ui.Current())
		env.Mount()
		kit.Toasts("Close")
		Mount(env)
		// Narrow, as the sidebar is: a popover goes beside its target.
		ui.Column().Style(s.Align(s.Start)).Children(func() {
			for _, id := range []string{
				"sidebar", "nav-mcp", "nav-skills", "nav-settings", "project-add", "project-resources", "project-search",
				"project-add-resource", "project-detail-panel", "project-multi-select",
			} {
				if !slices.Contains(absent, id) {
					page.TourAnchor(env, id, ui.Button(id))
				}
			}
		})
	}, 1200, 800)
	t.Cleanup(tt.Close)
	h := &harness{Tester: tt, Env: env}
	h.settle()
	return h
}

func (h *harness) click(t *testing.T, label string) {
	t.Helper()
	if err := h.Click(label); err != nil {
		t.Fatalf("%v; shown: %q", err, h.Texts())
	}
	h.settle()
}

func (h *harness) see(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		if !h.HasText(w) {
			t.Errorf("%q is not shown: %q", w, h.Texts())
		}
	}
}

func (h *harness) progress(t *testing.T) logic.OnboardingProgress {
	t.Helper()
	p, err := h.Env.Store.OnboardingProgress()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

const welcomeTitle = "歡迎使用 AgentButler"

func TestWelcomeOnceAndDismissed(t *testing.T) {
	h := open(t, false)
	h.see(t, welcomeTitle)
	h.Key(0, ui.KeyEscape)
	h.settle()
	if h.HasText(welcomeTitle) || !h.progress(t).HasSeenWelcome {
		t.Errorf("open %v, progress %+v", h.HasText(welcomeTitle), h.progress(t))
	}
	if open(t, true).HasText(welcomeTitle) {
		t.Error("shown again")
	}
}

// The welcome led straight into a second round of four steps.
func TestTheWelcomeIsTheOnlyRound(t *testing.T) {
	h := open(t, false)
	h.click(t, "下一步")
	h.click(t, "下一步")
	h.click(t, "開始使用")
	h.Advance(time.Second)
	h.settle()
	if h.HasText(welcomeTitle) || h.HasText("第 1 步，共 4 步") || !h.progress(t).HasSeenWelcome {
		t.Errorf("shown: %q, progress %+v", h.Texts(), h.progress(t))
	}
}

func TestProductTour(t *testing.T) {
	h := open(t, true)
	StartProductTour(h.Env)
	h.settle()
	h.see(t, "第 1 步，共 4 步")
	h.click(t, "下一步")
	h.see(t, "第 2 步，共 4 步")
	h.click(t, "返回")
	h.see(t, "第 1 步，共 4 步")
	for range 3 {
		h.click(t, "下一步")
	}
	h.click(t, "繼續")
	if p := h.progress(t); !p.CompletedTours.ProductMap {
		t.Errorf("progress %+v", p)
	}
}

func TestProjectTourAndSetupGuide(t *testing.T) {
	h := open(t, true)
	StartProjectTour(h.Env)
	h.settle()
	projects := h.Env.Projects()
	if len(projects) == 0 {
		// No project: the guide points at adding one, then the tour follows.
		h.see(t, "完成")
		if _, err := h.Env.Store.AddProject(logic.LocalConnectionID, "demo", "/srv/demo"); err != nil {
			t.Fatal(err)
		}
		h.Env.Queries.ProjectsChanged(logic.LocalConnectionID)
		h.settle()
		h.settle()
	}
	h.see(t, "第 1 步，共 5 步")
	for range 4 {
		h.click(t, "下一步")
	}
	h.click(t, "開始使用")
	if p := h.progress(t); !p.CompletedTours.ProjectWorkflow {
		t.Errorf("progress %+v", p)
	}
}

// Leaving the guide does not give up on the first project: its text promises the
// tour goes on once there is one.
func TestGuideLeftThenFirstProject(t *testing.T) {
	for name, leave := range map[string]func(*testing.T, *harness){
		"done":   func(t *testing.T, h *harness) { h.click(t, "完成") },
		"escape": func(t *testing.T, h *harness) { h.Key(0, ui.KeyEscape); h.settle() },
	} {
		t.Run(name, func(t *testing.T) {
			h := open(t, true)
			StartProjectTour(h.Env)
			h.settle()
			h.see(t, "完成")
			leave(t, h)
			if h.HasText("完成") {
				t.Fatalf("the guide stays: %q", h.Texts())
			}
			if _, err := h.Env.Store.AddProject(logic.LocalConnectionID, "demo", "/srv/demo"); err != nil {
				t.Fatal(err)
			}
			h.Env.Queries.ProjectsChanged(logic.LocalConnectionID)
			h.settle()
			h.settle()
			h.see(t, "第 1 步，共 5 步")
		})
	}
}

func TestEscapeLeavesATour(t *testing.T) {
	h := open(t, true)
	StartProductTour(h.Env)
	h.settle()
	h.see(t, "第 1 步，共 4 步")
	h.Key(0, ui.KeyEscape)
	h.settle()
	if h.HasText("第 1 步，共 4 步") || h.progress(t).CompletedTours.ProductMap {
		t.Errorf("still touring, or counted as done: %q", h.Texts())
	}
}

func TestMissingTargetIsTold(t *testing.T) {
	h := open(t, true, "sidebar")
	StartProductTour(h.Env)
	h.Advance(6 * time.Second)
	h.settle()
	h.see(t, "發生錯誤")
}

// Step "專案" renders the resource-to-project-to-agents picture drawn by
// page.LinksBetween rather than the agent-only page.Links picture.
func TestWelcomeProjectStepPicture(t *testing.T) {
	h := open(t, false)
	h.click(t, "下一步")
	h.click(t, "下一步")
	h.Advance(2 * time.Second)
	h.see(t, "專案", "開始使用")
	got := h.Image()

	// Crop strictly to the right-hand picture area of the dialog.
	var stepTop, stepRight, footerTop, footerRight float32
	for _, a := range h.AccessAll() {
		switch a.Name {
		case "技能":
			stepTop = a.Bounds.Y
		case "專案":
			stepRight = a.Bounds.X + a.Bounds.W
		case "開始使用":
			footerTop = a.Bounds.Y
			footerRight = a.Bounds.X + a.Bounds.W
		}
	}
	area := image.Rect(int(stepRight), int(stepTop)-40, int(footerRight), int(footerTop)).Intersect(got.Bounds())

	wantTester := ui.NewTesterWith(func() {
		kit.Themes(ui.Current())
		ui.Column().Style(s.Width(360), s.Height(180), s.Background(kit.Overlay), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Column().Style(s.Width(360), s.Height(180), s.Background(kit.SurfaceSecondary.Alpha(.6)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				page.LinksBetween(wizard[2].mark,
					[]page.Mark{page.Marks["skills"], page.Marks["mcp"], page.Marks["subAgents"]},
					[]string{"claude", "codex"}, new(time.Time))
			})
		})
	}, 360, 180, ui.TesterOptions{ReduceMotion: true})
	defer wantTester.Close()
	want := wantTester.Image()

	if diff := bestPatchDiff(got, area, want); diff > 1.5 {
		t.Errorf("projects step picture area does not match page.LinksBetween (min mean channel diff %.2f)", diff)
	}
}

// bestPatchDiff returns the smallest mean absolute RGB difference (0..255) of
// placing needle anywhere inside area of haystack.
func bestPatchDiff(haystack *image.RGBA, area image.Rectangle, needle *image.RGBA) float64 {
	nw, nh := needle.Bounds().Dx(), needle.Bounds().Dy()
	bestSum := ^uint64(0)
	for y := area.Min.Y; y <= area.Max.Y-nh; y++ {
		for x := area.Min.X; x <= area.Max.X-nw; x++ {
			var sum uint64
			for ny := range nh {
				hOff := (y+ny-haystack.Bounds().Min.Y)*haystack.Stride + (x-haystack.Bounds().Min.X)*4
				nOff := ny * needle.Stride
				for nx := range nw {
					for c := range 3 {
						a := int(haystack.Pix[hOff+nx*4+c])
						b := int(needle.Pix[nOff+nx*4+c])
						if a > b {
							sum += uint64(a - b)
						} else {
							sum += uint64(b - a)
						}
					}
				}
				if sum >= bestSum {
					break
				}
			}
			if sum < bestSum {
				bestSum = sum
			}
		}
	}
	return float64(bestSum) / float64(nw*nh*3)
}
