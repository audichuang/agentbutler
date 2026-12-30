package deeplink

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/pagetest"
	"github.com/audichuang/agentbutler/go-desktop/internal/store"
	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

// writes forwards to the recordings, keeping what was written and failing the
// writes whose path holds a key of fails.
type writes struct {
	inner http.Handler
	mu    sync.Mutex
	sent  []string
	fails map[string]string
	// refused answers an install that does not accept the warning signs.
	refused string
	// answer, when set, handles a non-GET request before the default rules.
	answer func(line string) (status int, body string, ok bool)
	hold   chan struct{}
}

func (b *writes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		b.inner.ServeHTTP(w, r)
		return
	}
	body, _ := io.ReadAll(r.Body)
	line := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1/") + " " + string(body)
	b.mu.Lock()
	b.sent = append(b.sent, line)
	failure := ""
	for match, reason := range b.fails {
		if strings.Contains(line, match) {
			failure = reason
		}
	}
	refused, answer, hold := b.refused, b.answer, b.hold
	b.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-r.Context().Done():
			return
		}
	}
	if answer != nil {
		if status, resp, ok := answer(line); ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			io.WriteString(w, resp)
			return
		}
	}
	if refused != "" && !strings.Contains(line, `"accept_findings":true`) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, refused)
		return
	}
	if failure != "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": failure, "code": "IO_ERROR"})
		return
	}
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	b.inner.ServeHTTP(w, r)
}

func (b *writes) lines() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.sent)
}

type harness struct {
	pagetest.Page
	b *writes
}

func open(t *testing.T, links ...string) *harness {
	t.Helper()
	Clear()
	for _, link := range links {
		intent, key := logic.ParseDeepLink(link)
		if intent == nil {
			t.Fatal(key)
		}
		Deliver(*intent)
	}
	h := &harness{b: &writes{inner: stub.New(stub.Options{})}}
	server := httptest.NewServer(h.b)
	t.Cleanup(func() {
		server.CloseClientConnections()
		server.Close()
	})
	view := func(e *page.Env, _ *ui.Route) {
		e.API = api.New(server.URL + "/api/v1")
		Mount(e)
	}
	h.Page = pagetest.Open(t, "/", view, stub.Options{}, func(s *store.Store) error { return nil })
	return h
}

func (h *harness) click(t *testing.T, label string) {
	t.Helper()
	err := h.Click(label)
	if err != nil {
		// Below the fold of a long review.
		h.Scroll(ui.Point{X: 600, Y: 400}, 0, 4000)
		h.Advance(time.Second)
		err = h.Click(label)
	}
	if err != nil {
		t.Fatalf("%v; shown: %q", err, h.Texts())
	}
	h.Settle(t)
}

func (h *harness) see(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		if !h.HasText(w) {
			t.Errorf("%q is not shown: %q", w, h.Texts())
		}
	}
}

const (
	skillLink = "aghub://import?type=skill&source=anthropics/skills&name=pdf&title=PDF%20Processing&author=Anthropic"
	// {"name":"github","transport":{"type":"stdio","command":"npx","args":["-y","srv"],"env":{"TOKEN":"<t>"}},"timeout":30}
	stdioLink = "aghub://import?type=mcp&payload=eyJuYW1lIjoiZ2l0aHViIiwidHJhbnNwb3J0Ijp7InR5cGUiOiJzdGRpbyIsImNvbW1hbmQiOiJucHgiLCJhcmdzIjpbIi15Iiwic3J2Il0sImVudiI6eyJUT0tFTiI6Ijx0PiJ9fSwidGltZW91dCI6MzB9"
)

func TestSkillImport(t *testing.T) {
	h := open(t, skillLink)
	h.see(t, "確認匯入", "PDF Processing", "anthropics/skills", "作者: Anthropic")
	for _, a := range h.AccessAll() {
		if a.Name == "PDF Processing" {
			h.MoveTo(a.Bounds.Center())
		}
	}
	h.Advance(2 * time.Second)
	h.see(t, "pdf") // the name installed, which the link's title hides
	h.click(t, "安裝")
	if sent := h.b.lines(); len(sent) != 0 {
		t.Fatalf("installed with no agent chosen: %q", sent)
	}
	h.click(t, "Claude Code")
	h.click(t, "安裝")
	want := `POST skills/install {"source":"anthropics/skills","agents":["claude"],"skills":["pdf"],"scope":"global","project_path":null,"install_all":false}`
	if sent := h.b.lines(); len(sent) != 1 || sent[0] != want {
		t.Errorf("sent %q", sent)
	}
	h.see(t, "安裝成功", "完成")
	h.click(t, "完成")
	if h.HasText("確認匯入") {
		t.Error("still open")
	}
}

func TestExecutableMcpNeedsConsent(t *testing.T) {
	h := open(t, stdioLink)
	h.see(t, "github", "STDIO", "npx", "30秒", `"TOKEN": "<t>"`)
	h.click(t, "Claude Code")
	h.click(t, "安裝")
	if sent := h.b.lines(); len(sent) != 0 {
		t.Fatalf("stored a command without consent: %q", sent)
	}
	h.click(t, "我了解此匯入會持久保存一個可執行命令，供代理稍後執行。")
	h.click(t, "安裝")
	sent := h.b.lines()
	if len(sent) != 1 || !strings.HasPrefix(sent[0], "POST agents/claude/mcps ") {
		t.Fatalf("sent %q", sent)
	}
	// Everything reviewed is what is stored, nothing more.
	var body, want map[string]any
	json.Unmarshal([]byte(strings.SplitN(sent[0], " ", 3)[2]), &body)
	json.Unmarshal([]byte(`{"name":"github","transport":{"type":"stdio","command":"npx","args":["-y","srv"],"env":{"TOKEN":"<t>"}},"timeout":30}`), &want)
	if !reflect.DeepEqual(body, want) {
		t.Errorf("sent %v, want %v", body, want)
	}
	h.see(t, "安裝成功")
}

func TestPartialFailureAndTheNextLink(t *testing.T) {
	h := open(t, stdioLink, skillLink)
	h.b.fails = map[string]string{"agents/codex/mcps": "disk full"}
	h.click(t, "Claude Code")
	h.click(t, "Codex")
	h.click(t, "我了解此匯入會持久保存一個可執行命令，供代理稍後執行。")
	h.click(t, "安裝")
	plain := h.Env.T.T("installErrorDiskFull")
	h.see(t, "安裝成功", plain, h.Env.T.T("errorBoundaryDetailsToggle"))
	if h.HasText("disk full") {
		t.Error("raw error shown before opening technical details")
	}
	if _, ok := h.AccessByRole(ui.RoleAlert, plain); !ok {
		t.Errorf("failed row missing RoleAlert %q", plain)
	}
	h.click(t, h.Env.T.T("errorBoundaryDetailsToggle"))
	h.see(t, "disk full")
	if h.HasText("安裝中...") {
		t.Error("still installing")
	}
	// The next link shows once this one is closed.
	h.click(t, "完成")
	h.see(t, "PDF Processing")
	h.click(t, "取消")
	if h.HasText("確認匯入") || len(h.b.lines()) != 2 {
		t.Errorf("open or wrote: %q %q", h.Texts(), h.b.lines())
	}
}

func TestFailedSkillImportSaysWhy(t *testing.T) {
	h := open(t, skillLink)
	h.b.fails = map[string]string{"skills/install": "clone failed"}
	h.click(t, "Claude Code")
	h.click(t, "安裝")
	h.see(t, "clone failed", "完成")
}

func TestLinkArrivingWhileRunning(t *testing.T) {
	h := open(t)
	if h.HasText("確認匯入") {
		t.Fatal("open with nothing to review")
	}
	intent, _ := logic.ParseDeepLink(skillLink)
	Deliver(*intent)
	h.Settle(t)
	h.see(t, "PDF Processing")
}

func TestSkillImportWithWarningSigns(t *testing.T) {
	h := open(t, skillLink)
	h.b.refused = `{"success":false,"agents":[{"name":"pdf","agent":"claude","success":false,"error":"run --accept-findings","code":"SKILL_AUDIT_BLOCKED","skill":"pdf","judged":{"pdf":"h1"},"findings":[{"rule":"download-exec","severity":"block","file":"install.sh","line":2,"excerpt":"x"}]}]}`
	h.click(t, "Claude Code")
	h.click(t, "安裝")
	h.see(t, "install.sh:2", "沒有安裝：發現可疑跡象")
	if h.HasText("run --accept-findings") {
		t.Error("the server's text shows")
	}
	h.click(t, "仍要安裝")
	for range 20 {
		h.Advance(50 * time.Millisecond)
		time.Sleep(10 * time.Millisecond)
	}
	if sent := h.b.lines(); len(sent) != 2 || !strings.Contains(sent[1], `"accept_findings":true`) || !strings.Contains(sent[1], `"judged":{"pdf":"h1"}`) || h.HasText("沒有安裝：發現可疑跡象") {
		t.Errorf("sent %q, shown %q", sent, h.Texts())
	}
}

func (h *harness) until(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		h.Advance(50 * time.Millisecond)
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("never happened: %q", h.Texts())
}

// Retrying one failed MCP agent resends only that agent, keeps the other rows,
// and disables retry buttons while any row is pending.
func TestRetryOneAgentMcp(t *testing.T) {
	h := open(t, stdioLink)
	h.b.fails = map[string]string{"agents/codex/mcps": "disk full", "agents/gemini/mcps": "disk full"}
	h.click(t, "Claude Code")
	h.click(t, "Codex")
	h.click(t, "Gemini CLI")
	h.click(t, "我了解此匯入會持久保存一個可執行命令，供代理稍後執行。")
	h.click(t, "安裝")
	h.see(t, "安裝成功", h.Env.T.T("installErrorDiskFull"))

	hold := make(chan struct{})
	h.b.mu.Lock()
	h.b.fails = nil
	h.b.hold = hold
	h.b.mu.Unlock()

	h.click(t, "重試 Codex")
	h.until(t, func() bool { return h.HasText("安裝中...") })
	// Claude's row stayed installed, and the other failed row's retry is disabled while pending.
	h.see(t, "安裝成功")
	retryGemini, ok := h.AccessByRole(ui.RoleButton, "重試 Gemini CLI")
	if !ok || !retryGemini.Disabled {
		t.Errorf("other retry button while pending: ok=%v disabled=%v", ok, retryGemini.Disabled)
	}
	close(hold)
	h.until(t, func() bool { return !h.HasText("安裝中...") })
	sent := h.b.lines()
	if len(sent) != 4 || !strings.HasPrefix(sent[3], "POST agents/codex/mcps ") {
		t.Errorf("retry sent %q", sent)
	}
}

// Retrying one failed skill agent resends only that agent, keeps the other
// rows, and never reuses an earlier consent to warning-sign findings.
func TestRetryOneAgentSkillAndFreshConsent(t *testing.T) {
	refusedBoth := `{"success":false,"agents":[{"name":"pdf","agent":"claude","success":false,"error":"run --accept-findings","code":"SKILL_AUDIT_BLOCKED","skill":"pdf","judged":{"pdf":"h1"},"findings":[{"rule":"download-exec","severity":"block","file":"install.sh","line":2,"excerpt":"x"}]},{"name":"pdf","agent":"codex","success":false,"error":"run --accept-findings","code":"SKILL_AUDIT_BLOCKED","skill":"pdf","judged":{"pdf":"h1"},"findings":[{"rule":"download-exec","severity":"block","file":"install.sh","line":2,"excerpt":"x"}]}]}`
	refusedCodex := `{"success":false,"agents":[{"name":"pdf","agent":"codex","success":false,"error":"run --accept-findings","code":"SKILL_AUDIT_BLOCKED","skill":"pdf","judged":{"pdf":"h2"},"findings":[{"rule":"download-exec","severity":"block","file":"install.sh","line":2,"excerpt":"x"}]}]}`
	h := open(t, skillLink)
	step := 0
	h.b.mu.Lock()
	h.b.answer = func(line string) (int, string, bool) {
		if !strings.HasPrefix(line, "POST skills/install ") {
			return 0, "", false
		}
		step++
		switch step {
		case 1:
			return 200, refusedBoth, true
		case 2:
			// First consent: claude succeeds, codex fails with an auth error.
			return 200, `{"success":false,"agents":[{"name":"pdf","agent":"claude","success":true,"error":null},{"name":"pdf","agent":"codex","success":false,"error":"Failed to access repository: authentication required","code":"CLONE_FAILED"}]}`, true
		case 3:
			// Retry codex: refused again; must NOT have reused accept_findings.
			return 200, refusedCodex, true
		default:
			return 200, `{"success":true,"agents":[{"name":"pdf","agent":"codex","success":true,"error":null}]}`, true
		}
	}
	h.b.mu.Unlock()

	h.click(t, "Claude Code")
	h.click(t, "Codex")
	h.click(t, "安裝")
	h.until(t, func() bool { return h.HasText("仍要安裝") })
	h.click(t, "仍要安裝")
	authPlain := h.Env.T.T("installErrorAuthGitHub")
	h.until(t, func() bool { return h.HasText(authPlain) })
	h.see(t, "安裝成功", authPlain)

	h.click(t, "重試 Codex")
	h.until(t, func() bool { return h.HasText("仍要安裝") })
	sent := h.b.lines()
	if len(sent) != 3 || !strings.Contains(sent[2], `"agents":["codex"]`) || strings.Contains(sent[2], `"accept_findings":true`) || strings.Contains(sent[2], `"judged"`) {
		t.Fatalf("retry reused consent or sent wrong agents: %q", sent)
	}
	h.click(t, "仍要安裝")
	h.until(t, func() bool { return !h.HasText("沒有安裝：發現可疑跡象") && !h.HasText("重試 Codex") })
	sent = h.b.lines()
	if len(sent) != 4 || !strings.Contains(sent[3], `"agents":["codex"]`) || !strings.Contains(sent[3], `"accept_findings":true`) || !strings.Contains(sent[3], `"judged":{"pdf":"h2"}`) {
		t.Errorf("after fresh consent sent: %q", sent)
	}
}

// Closing the dialog while pending toasts what the dialog would say and never leaks
// results into the next link.
func TestClosedWhilePendingToastsWhy(t *testing.T) {
	h := open(t, stdioLink, skillLink)
	hold := make(chan struct{})
	h.b.mu.Lock()
	h.b.fails = map[string]string{"agents/codex/mcps": "disk full"}
	h.b.hold = hold
	h.b.mu.Unlock()

	h.click(t, "Codex")
	h.click(t, "我了解此匯入會持久保存一個可執行命令，供代理稍後執行。")
	h.click(t, "安裝")
	h.until(t, func() bool { return h.HasText("安裝中...") })
	h.click(t, "完成")
	h.until(t, func() bool { return h.HasText("PDF Processing") })
	close(hold)
	h.until(t, func() bool { return h.HasText("Codex: " + h.Env.T.T("installErrorDiskFull")) })
	// The next link stays in picker phase with no leaked result rows.
	if h.HasText("安裝成功") || h.HasText(h.Env.T.T("retry")) {
		t.Errorf("earlier opening leaked into the next link: %q", h.Texts())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Request timeouts say requestTimedOut in the open dialog and in the toast of a
// closed dialog.
func TestInstallTimeoutSaysRequestTimedOut(t *testing.T) {
	t.Run("open dialog", func(t *testing.T) {
		h := open(t, skillLink)
		base := h.Env.API.HTTP.Transport
		if base == nil {
			base = http.DefaultTransport
		}
		h.Env.API.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/skills/install") {
				return nil, &api.TimeoutError{Method: r.Method, URL: r.URL.String(), Err: context.DeadlineExceeded}
			}
			return base.RoundTrip(r)
		})}
		h.click(t, "Claude Code")
		h.click(t, "安裝")
		want := h.Env.T.T("requestTimedOut")
		h.until(t, func() bool { return h.HasText(want) })
		if h.HasText(h.Env.T.T("installErrorNetworkGitHub")) {
			t.Fatalf("timeout misclassified as GitHub network error: %q", h.Texts())
		}
	})
	t.Run("closed dialog toast", func(t *testing.T) {
		h := open(t, skillLink)
		hold := make(chan struct{})
		base := h.Env.API.HTTP.Transport
		if base == nil {
			base = http.DefaultTransport
		}
		h.Env.API.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/skills/install") {
				<-hold
				return nil, &api.TimeoutError{Method: r.Method, URL: r.URL.String(), Err: context.DeadlineExceeded}
			}
			return base.RoundTrip(r)
		})}
		h.click(t, "Claude Code")
		h.click(t, "安裝")
		h.until(t, func() bool { return h.HasText("安裝中...") })
		h.click(t, "完成")
		close(hold)
		want := "Claude Code: " + h.Env.T.T("requestTimedOut")
		h.until(t, func() bool { return h.HasText(want) })
	})
}

// Switching to another host after starting an install keeps the warning-signs
// resend and per-agent retry on the original host.
func TestHostSwitchKeepsOriginalClient(t *testing.T) {
	refused := `{"success":false,"agents":[{"name":"pdf","agent":"claude","success":false,"error":"run --accept-findings","code":"SKILL_AUDIT_BLOCKED","skill":"pdf","judged":{"pdf":"h1"},"findings":[{"rule":"download-exec","severity":"block","file":"install.sh","line":2,"excerpt":"x"}]}]}`
	t.Run("warning resend after close and host switch", func(t *testing.T) {
		h := open(t, skillLink)
		hold := make(chan struct{})
		h.b.mu.Lock()
		h.b.refused = refused
		h.b.hold = hold
		h.b.mu.Unlock()

		second := &writes{inner: stub.New(stub.Options{})}
		s2 := httptest.NewServer(second)
		t.Cleanup(s2.Close)
		client2 := api.New(s2.URL + "/api/v1")

		h.click(t, "Claude Code")
		h.click(t, "安裝")
		h.until(t, func() bool { return h.HasText("安裝中...") })
		h.click(t, "完成")

		h.Env.Switch("other")
		h.Env.Serve(client2)
		h.b.mu.Lock()
		h.b.hold = nil
		h.b.mu.Unlock()
		close(hold)

		h.until(t, func() bool { return h.HasText("仍要安裝") })
		h.click(t, "仍要安裝")
		h.until(t, func() bool { return len(h.b.lines())+len(second.lines()) >= 2 })
		h.Advance(300 * time.Millisecond)
		if got := second.lines(); len(got) != 0 {
			t.Errorf("resend hit the new host: %q", got)
		}
		if got := h.b.lines(); len(got) != 2 || !strings.Contains(got[1], `"accept_findings":true`) {
			t.Errorf("original host sent %q", got)
		}
	})
	t.Run("retry after host switch", func(t *testing.T) {
		h := open(t, stdioLink)
		h.b.fails = map[string]string{"agents/codex/mcps": "disk full"}
		second := &writes{inner: stub.New(stub.Options{})}
		s2 := httptest.NewServer(second)
		t.Cleanup(s2.Close)
		client2 := api.New(s2.URL + "/api/v1")

		h.click(t, "Codex")
		h.click(t, "我了解此匯入會持久保存一個可執行命令，供代理稍後執行。")
		h.click(t, "安裝")
		h.until(t, func() bool { return h.HasText("重試 Codex") })

		h.b.mu.Lock()
		h.b.fails = nil
		h.b.mu.Unlock()
		h.Env.Serve(client2)

		h.click(t, "重試 Codex")
		h.until(t, func() bool { return len(h.b.lines())+len(second.lines()) >= 2 })
		h.Advance(300 * time.Millisecond)
		if got := second.lines(); len(got) != 0 {
			t.Errorf("retry hit the new host: %q", got)
		}
		if got := h.b.lines(); len(got) != 2 {
			t.Errorf("original host sent %q", got)
		}
	})
}

// The hold handler exits when the request context is cancelled so a failing
// test does not hang waiting for hold.
func TestWritesHoldEndsOnContextCancel(t *testing.T) {
	b := &writes{inner: stub.New(stub.Options{}), hold: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/api/v1/skills/install", strings.NewReader("{}"))
	req = req.WithContext(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		b.ServeHTTP(httptest.NewRecorder(), req)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		close(b.hold)
		t.Fatal("writes.ServeHTTP did not return when request context was cancelled")
	}
}
