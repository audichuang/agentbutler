package page_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/pagetest"
	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

// A toast with many errors grew out of the window at the top and went after four
// seconds.
func TestLongErrorsGetADialog(t *testing.T) {
	p := pagetest.Open(t, "/", func(*page.Env, *ui.Route) {}, stub.Options{Page: "mcp"}, nil)
	title := p.Env.T.T("errorBoundaryTitle")
	dialog := func() (ui.AccessInfo, bool) { return p.AccessByRole(ui.RoleDialog, title) }
	say := func(lines ...string) {
		p.Env.ToastFailures(lines)
		p.Advance(50 * time.Millisecond)
		p.Advance(time.Second)
	}

	say("db: read only")
	if _, ok := dialog(); ok || !p.HasText("db: read only") {
		t.Fatalf("a short error: dialog %v, shown %q", ok, p.Texts())
	}

	var lines []string
	for i := range 40 {
		lines = append(lines, fmt.Sprintf("skill-%d: read only", i))
	}
	say(lines...)
	box, ok := dialog()
	if !ok || !p.HasText(strings.Join(lines, "\n")) {
		t.Fatalf("no dialog with every error: %q", p.Texts())
	}
	if box.Bounds.Y < 0 || box.Bounds.Y+box.Bounds.H > 800 {
		t.Errorf("it is out of the window: %+v", box.Bounds)
	}
	// One that comes meanwhile is added.
	p.Env.Toast(kit.ToastOptions{Status: kit.StatusDanger, Title: strings.Repeat("壞", 100)})
	p.Advance(50 * time.Millisecond)
	p.Advance(time.Second)
	if !p.HasText(strings.Repeat("壞", 100)) || !p.HasText(strings.Join(lines, "\n")) {
		t.Error("the second error took the place of the first, or is not there")
	}

	if err := p.Click(p.Env.T.T("copy")); err != nil {
		t.Fatal(err)
	}
	p.Advance(50 * time.Millisecond)
	if got := p.Clipboard(); !strings.Contains(got, lines[39]) || !strings.HasSuffix(got, "壞") {
		t.Errorf("copied %q", got)
	}
	p.Key(0, ui.KeyEscape)
	p.Advance(time.Second)
	if _, ok := dialog(); ok {
		t.Fatal("it does not close")
	}
	say("a: 1", "b: 2", "c: 3", "d: 4")
	if _, ok := dialog(); !ok || p.HasText(strings.Join(lines, "\n")) {
		t.Error("the next error: no dialog, or the old ones are in it")
	}
}
