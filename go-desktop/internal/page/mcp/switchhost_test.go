package mcp_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/mcp"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/pagetest"
	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

// A write goes to the host that was shown when its button was pressed, however
// late its goroutine gets to run.
func TestAWriteStaysOnTheHostItWasPressedOn(t *testing.T) {
	for name, c := range map[string]struct {
		ready  func(h harness)
		button string
		writes int
	}{
		"create": {func(h harness) {
			h.click(h.tr("addMcpServer"))
			h.click(h.tr("manualCreation"))
			h.into(h.tr("name"), "fs-two")
			h.into(h.tr("command"), "npx")
		}, "create", 1},
		"delete": {func(h harness) { h.click(h.tr("deleteTooltip")) }, "deleteMcpServer", 2},
		"transfer": {func(h harness) {
			h.click(h.tr("transfer"))
			h.click(h.tr("selectScopePlaceholder"))
			h.click("demo-app")
			h.until("the agents", func() bool {
				return slices.ContainsFunc(h.AccessAll(), func(a ui.AccessInfo) bool { return a.Name == "Codex" && (a.Selectable || a.Role == ui.RoleCheckBox) })
			})
			h.tag("Codex")
		}, "transfer", 1},
	} {
		t.Run(name, func(t *testing.T) {
			first, second := &backend{}, &backend{}
			h := open(t, "/mcp", first, stub.Options{}, project)
			c.ready(h)
			server := httptest.NewServer(second)
			t.Cleanup(server.Close)
			client := api.New(server.URL + "/api/v1")
			at := h.ready(h.tr(c.button))
			// With one processor the press's goroutine waits for this one to
			// block, so the switch comes first.
			defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
			h.ClickAt(at)
			h.Env.Switch("other")
			h.Env.Serve(client)
			h.until("writes", func() bool { return len(first.sent())+len(second.sent()) >= c.writes })
			h.pass(300 * time.Millisecond)
			if got := second.sent(); len(got) != 0 {
				t.Errorf("the other host was sent %q", got)
			}
			if got := first.sent(); len(got) != c.writes {
				t.Errorf("the first host was sent %q", got)
			}
		})
	}
}

// ready waits for the button of name and says where to press it.
func (h harness) ready(name string) (at ui.Point) {
	h.t.Helper()
	h.until("button "+name, func() bool {
		all := h.AccessAll()
		i := slices.IndexFunc(all, func(a ui.AccessInfo) bool { return a.Name == name && a.Role == ui.RoleButton && !a.Disabled })
		if i >= 0 {
			at = all[i].Bounds.Center()
		}
		return i >= 0
	})
	return at
}

// Saving reads first and writes after: a switch between the two must not move
// the write.
func TestAnEditStaysOnTheHostItWasCheckedOn(t *testing.T) {
	checking, release := make(chan struct{}, 2), make(chan struct{})
	first, second := &backend{}, &backend{}
	h := open(t, "/mcp", first, stub.Options{}, nil)
	h.click(h.tr("editTooltip"))
	h.into(h.tr("name"), "gh")
	first.mu.Lock()
	first.read = func(r *http.Request) (int, string, bool) {
		if strings.HasSuffix(r.URL.Path, "/mcps/github") {
			checking <- struct{}{}
			<-release
		}
		return 0, "", false
	}
	first.mu.Unlock()
	h.down()
	h.click(h.tr("save"))
	<-checking
	<-checking
	h.moveTo(second)
	close(release)
	h.until("writes", func() bool { return len(first.sent())+len(second.sent()) >= 2 })
	h.pass(300 * time.Millisecond)
	if got := second.sent(); len(got) != 0 {
		t.Errorf("the other host was sent %q", got)
	}
	if got := first.sent(); len(got) != 2 {
		t.Errorf("the first host was sent %q", got)
	}
}

// A save that ends after the user went to another page leaves them there.
func TestASaveDoesNotBringBackThePageLeft(t *testing.T) {
	for name, start := range map[string]func(h harness){
		"edit": func(h harness) {
			h.click(h.tr("editTooltip"))
			h.into(h.tr("name"), "gh")
			h.down()
			h.click(h.tr("save"))
		},
		"create": func(h harness) {
			h.click(h.tr("addMcpServer"))
			h.click(h.tr("manualCreation"))
			h.into(h.tr("name"), "fs-two")
			h.into(h.tr("command"), "npx")
			h.button(h.tr("create"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			release := make(chan struct{})
			b := &backend{write: func(string) (int, string) { <-release; return 200, `{"results":[]}` }}
			server := httptest.NewServer(b)
			t.Cleanup(server.Close)
			up, _ := url.Parse(server.URL)
			shown := ui.NewSignal(true)
			h := harness{pagetest.Open(t, "/mcp", func(e *page.Env, r *ui.Route) {
				kit.DynamicOn(shown.Get, func(on bool) {
					if on {
						mcp.View(e, r)
					}
				})
			}, stub.Options{Upstream: up}, nil), t, b}
			start(h)
			h.until("the write", func() bool { return len(b.sent()) > 0 })
			h.Env.Router.Replace("/sub-agents")
			shown.Set(false)
			h.pass(300 * time.Millisecond)
			close(release)
			h.pass(2 * time.Second)
			if at := h.Env.Router.Location(); at != "/sub-agents" {
				t.Errorf("the user was taken to %s", at)
			}
		})
	}
}
