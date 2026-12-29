package coverage_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/coverage"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/pagetest"
	"github.com/audichuang/agentbutler/go-desktop/internal/store"
	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

// spy records what the page sends, and answers or holds back a write as told.
type spy struct {
	mu     sync.Mutex
	sent   []string // "METHOD path?query body"
	status int      // of a write; 0 forwards it to the stub
	answer string
	hold   chan struct{}
	lists  map[string]string // what GET of a path answers instead of the stub
	check  chan struct{}     // holds what a removal asks first
}

func (s *spy) RoundTrip(r *http.Request) (*http.Response, error) {
	line := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1/")
	if r.URL.RawQuery != "" {
		line += "?" + r.URL.RawQuery
	}
	if r.Body != nil {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		r.Body = io.NopCloser(strings.NewReader(string(b)))
		line += " " + string(b)
	}
	s.mu.Lock()
	s.sent = append(s.sent, line)
	status, answer, hold, check := s.status, s.answer, s.hold, s.check
	list, listed := s.lists[strings.TrimPrefix(r.URL.Path, "/api/v1/")]
	s.mu.Unlock()
	if check != nil && strings.HasSuffix(r.URL.Path, "/mcps/native") {
		<-check
	}
	if r.Method == http.MethodGet && listed {
		return &http.Response{
			StatusCode: 200, Request: r, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(list)),
		}, nil
	}
	if r.Method == http.MethodPost {
		if hold != nil {
			<-hold
		}
		if status != 0 {
			return &http.Response{
				StatusCode: status, Request: r, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(answer)),
			}, nil
		}
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (s *spy) lines(prefix string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.sent), func(l string) bool { return !strings.HasPrefix(l, prefix) })
}

func open(t *testing.T, o stub.Options, prepare func(*store.Store) error) (pagetest.Page, *spy) {
	t.Helper()
	p := pagetest.Open(t, "/coverage", coverage.View, o, prepare)
	s := &spy{}
	p.Env.API.HTTP = &http.Client{Transport: s}
	return p, s
}

func click(t *testing.T, p pagetest.Page, label string) {
	t.Helper()
	if p.Click(label) != nil { // below the fold
		p.Wheel(ui.Point{X: 600, Y: 500}, 0, 2000, true, 0)
		p.Advance(50 * time.Millisecond)
		if err := p.Click(label); err != nil {
			t.Fatalf("%v: %q", err, p.Texts())
		}
	}
	p.Advance(100 * time.Millisecond)
}

func shows(t *testing.T, p pagetest.Page, want ...string) {
	t.Helper()
	for _, w := range want {
		if !p.HasText(w) {
			t.Errorf("missing %q: %q", w, p.Texts())
		}
	}
}

// until waits for a request's answer to reach the screen.
func until(t *testing.T, p pagetest.Page, ok func() bool) {
	t.Helper()
	// A count of turns runs out before a retry does on a busy machine.
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		p.Advance(50 * time.Millisecond)
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("never happened: %q", p.Texts())
}

const long = "a-very-long-skill-name-for-release-checklists-and-post-mortem-reviews-across-teams-2026"

// cell is the name a cell of the table has in zh-Hant.
func cell(resource, agent string, installed bool) string {
	state := "可新增"
	if installed {
		state = "已安裝"
	}
	return resource + " — " + agent + "：" + state
}

func has(p pagetest.Page, label string) bool {
	_, ok := p.Find(label)
	return ok
}

func TestMatrix(t *testing.T) {
	p, _ := open(t, stub.Options{}, nil)
	shows(t, p, "覆蓋", "技能", "MCP 伺服器", "Claude Code", "OpenCode", "pdf", long, "會議紀錄整理與行動項目追蹤", "內部知識庫搜尋伺服器")
	for _, label := range []string{cell("pdf", "Claude Code", true), cell("pdf", "Gemini CLI", false), cell("playwright", "Gemini CLI", true)} {
		if !has(p, label) {
			t.Errorf("no cell %q", label)
		}
	}
	// Pi has no MCP support.
	if has(p, cell("github", "Pi", false)) {
		t.Error("an agent without MCP can take a server")
	}
}

func TestAddAndRemove(t *testing.T) {
	p, s := open(t, stub.Options{}, nil)
	click(t, p, cell("pdf", "Gemini CLI", false))
	until(t, p, func() bool { return len(s.lines("GET agents/all/skills")) > 0 })
	// OpenCode reads the folder that Gemini CLI does.
	want := `POST skills/reconcile {"source":{"agent":"claude","scope":"global","project_root":null,"name":"pdf"},"added":["gemini","opencode"],"removed":null,"confirm":true}`
	if got := s.lines("POST"); !slices.Equal(got, []string{want}) {
		t.Errorf("sent %q", got)
	}
	p.Settle(t)
	click(t, p, cell("playwright", "Gemini CLI", true))
	// The files are read first, then written.
	until(t, p, func() bool { return len(s.lines("POST mcps")) > 0 })
	p.Settle(t)
	want = `POST mcps/reconcile {"source":{"agent":"claude","scope":"global","project_root":null,"name":"playwright"},"added":null,"removed":["gemini"],"confirm":true}`
	if got := s.lines("POST mcps"); !slices.Equal(got, []string{want}) {
		t.Errorf("sent %q", got)
	}
	if len(p.Alerts()) != 0 {
		t.Errorf("a write that worked raised %q", p.Alerts())
	}
}

// Up to 0.1.15 each had a link of its own: one click took both.
func TestRemovingLeavesALinkOfAnothersOwn(t *testing.T) {
	p, s := open(t, stub.Options{}, nil)
	skill := func(agent, at string) string {
		return `{"name":"twin","enabled":true,"source_path":"` + at + `/SKILL.md","canonical_path":"/store/SKILL.md","description":"","author":null,"version":null,"tools":[],"source":"global","agent":"` + agent + `","shared_with":[],"already_installed":false}`
	}
	for i, c := range []struct{ gemini, opencode, removed string }{
		{"/g/twin", "/o/twin", `["gemini"]`},
		{"/shared/twin", "/shared/twin", `["gemini","opencode"]`},
	} {
		s.mu.Lock()
		s.lists = map[string]string{"agents/all/skills": "[" + skill("claude", "/c/twin") + "," + skill("gemini", c.gemini) + "," + skill("opencode", c.opencode) + "]"}
		s.mu.Unlock()
		p.Env.Queries.SkillsWritten()
		until(t, p, func() bool { return has(p, cell("twin", "Gemini CLI", true)) })
		p.Settle(t)
		click(t, p, cell("twin", "Gemini CLI", true))
		until(t, p, func() bool { return len(s.lines("POST")) == i+1 })
		if sent := s.lines("POST")[i]; !strings.Contains(sent, `"removed":`+c.removed) {
			t.Errorf("%+v: sent %s", c, sent)
		}
		p.Settle(t)
	}
}

// One click deleted a copy that exists nowhere else.
func TestRemovingAnOwnCopyAsks(t *testing.T) {
	p, s := open(t, stub.Options{}, nil)
	skill := func(agent, store string) string {
		return `{"name":"twin","enabled":true,"source_path":"/x/SKILL.md","canonical_path":` + store + `,"description":"","author":null,"version":null,"tools":[],"source":"global","agent":"` + agent + `","shared_with":[],"already_installed":false}`
	}
	server := func(agent, command string) string {
		return `{"name":"db","enabled":true,"transport":{"type":"stdio","command":"` + command + `"},"timeout":null,"source":"global","agent":"` + agent + `"}`
	}
	s.mu.Lock()
	s.lists = map[string]string{
		"agents/all/skills": "[" + skill("claude", "null") + "," + skill("codex", `"/store/SKILL.md"`) + "]",
		"agents/all/mcps":   "[" + server("claude", "mine") + "," + server("codex", "same") + "," + server("gemini", "same") + "]",
	}
	s.mu.Unlock()
	p.Env.Queries.SkillsWritten()
	p.Env.Queries.McpsWritten()
	for _, c := range []struct {
		name, agent string
		asks        bool
	}{{"twin", "Claude Code", true}, {"twin", "Codex", false}, {"db", "Claude Code", true}, {"db", "Codex", false}} {
		before := len(s.lines("POST"))
		until(t, p, func() bool { return has(p, cell(c.name, c.agent, true)) })
		click(t, p, cell(c.name, c.agent, true))
		until(t, p, func() bool { return p.HasText("移除「"+c.name+"」") || len(s.lines("POST")) > before })
		p.Advance(time.Second)
		if asked := p.HasText("移除「" + c.name + "」"); asked != c.asks || asked && len(s.lines("POST")) != before {
			t.Fatalf("%s of %s: asked %v, sent %q", c.name, c.agent, asked, s.lines("POST")[before:])
		}
		if c.asks {
			click(t, p, "取消")
			p.Advance(time.Second)
			click(t, p, cell(c.name, c.agent, true))
			until(t, p, func() bool { return p.HasText("移除「" + c.name + "」") })
			p.Advance(time.Second)
			click(t, p, "刪除")
		}
		until(t, p, func() bool { return len(s.lines("POST")) == before+1 })
		p.Settle(t)
	}
}

// The list still shows one shared server; Claude's was changed since.
func TestRemovingReadsTheFilesAgain(t *testing.T) {
	server := func(agent, command string) string {
		return `{"name":"db","enabled":true,"transport":{"type":"stdio","command":"` + command + `"},"timeout":null,"source":"global","agent":"` + agent + `"}`
	}
	p, s := open(t, stub.Options{}, nil)
	lists := func(claude string) {
		s.mu.Lock()
		s.lists = map[string]string{"agents/all/mcps": "[" + server("claude", claude) + "," + server("codex", "same") + "]"}
		s.mu.Unlock()
	}
	lists("same")
	p.Env.Queries.McpsWritten()
	until(t, p, func() bool { return has(p, cell("db", "Claude Code", true)) })
	lists("mine")
	click(t, p, cell("db", "Claude Code", true))
	until(t, p, func() bool { return p.HasText("移除「db」") })
	click(t, p, "取消")
	p.Advance(time.Second)
	// The same command, with fields no list shows.
	lists("same")
	s.mu.Lock()
	s.lists["mcps/native"] = `[{"agent":"claude","name":"db"}]`
	s.mu.Unlock()
	click(t, p, cell("db", "Claude Code", true))
	until(t, p, func() bool { return p.HasText("移除「db」") })
	if got := s.lines("POST"); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}

func TestLastInstallStays(t *testing.T) {
	p, s := open(t, stub.Options{}, nil)
	click(t, p, cell("docx", "Claude Code", true))
	p.Advance(time.Second)
	shows(t, p, "這是最後一個代理")
	if got := s.lines("POST"); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}

func TestPendingCellBlocksTheRest(t *testing.T) {
	p, s := open(t, stub.Options{}, nil)
	s.hold = make(chan struct{})
	click(t, p, cell("pdf", "Gemini CLI", false))
	shows(t, p, "Loading")
	// The request leaves on another goroutine.
	until(t, p, func() bool { return len(s.lines("POST")) == 1 })
	click(t, p, cell("docx", "Codex", false))
	p.Advance(time.Second)
	if got := s.lines("POST"); len(got) != 1 {
		t.Errorf("a second write started while one was pending: %q", got)
	}
	close(s.hold)
	until(t, p, func() bool { return !p.HasText("Loading") })
	p.Settle(t)
	click(t, p, cell("docx", "Codex", false))
	until(t, p, func() bool { return len(s.lines("POST")) == 2 })
}

// The cell being written keeps the accent frame and tint a browser's hover
// leaves it, and every cell refuses the pointer meanwhile.
func TestWritingCellLooksBusy(t *testing.T) {
	p, s := open(t, stub.Options{}, nil)
	s.hold = make(chan struct{})
	defer close(s.hold)
	// How much bluer than red the frame and the fill of a cell are.
	blue := func(label string) (frame, fill int) {
		t.Helper()
		info, ok := p.AccessNamed(label)
		if !ok {
			t.Fatalf("no cell %q", label)
		}
		img := p.Image()
		scale := float32(img.Bounds().Dx()) / 1200
		b := info.Bounds
		at := func(x, y float32) int {
			c := img.RGBAAt(int(x*scale), int(y*scale))
			return int(c.B) - int(c.R)
		}
		return at(b.X, b.Y+b.H/2), at(b.X+3, b.Y+3)
	}
	idle, other := cell("pdf", "Gemini CLI", false), cell("docx", "Codex", false)
	if frame, fill := blue(idle); frame > 10 || fill > 5 {
		t.Fatalf("a resting cell is tinted: frame %d fill %d", frame, fill)
	}
	click(t, p, idle)
	p.MoveTo(ui.Point{X: 600, Y: 20})
	p.Advance(time.Second)
	if frame, fill := blue(idle); frame < 30 || fill < 10 {
		t.Errorf("the writing cell: frame %d fill %d", frame, fill)
	}
	if frame, fill := blue(other); frame > 10 || fill > 5 {
		t.Errorf("another cell is tinted: frame %d fill %d", frame, fill)
	}
	info, _ := p.AccessNamed(other)
	p.MoveTo(info.Bounds.Center())
	p.Advance(100 * time.Millisecond)
	if got := p.Cursor(); got != style.CursorNotAllowed {
		t.Errorf("cursor %v over a cell while one is written", got)
	}
}

func TestPartialFailureAndError(t *testing.T) {
	p, s := open(t, stub.Options{}, nil)
	s.status, s.answer = 200, `{"success_count":0,"failed_count":1,"results":[{"agent":"gemini","scope":"global","project_root":null,"action":"copy","success":false,"ok":false,"already_present":false,"error":"gemini reads the shared copy"}]}`
	click(t, p, cell("pdf", "Gemini CLI", false))
	until(t, p, func() bool { return p.HasText("更新覆蓋失敗,請再試一次。: gemini reads the shared copy") })
	p.Settle(t)
	reads := len(s.lines("GET agents/all/mcps"))
	s.mu.Lock()
	s.status, s.answer = 500, `{"error":"disk is full","code":"IO"}`
	s.mu.Unlock()
	click(t, p, cell("filesystem", "Codex", false))
	until(t, p, func() bool { return p.HasText("disk is full") })
	// A write that failed may have written part of it.
	until(t, p, func() bool { return len(s.lines("GET agents/all/mcps")) > reads })
}

func TestSearch(t *testing.T) {
	p, _ := open(t, stub.Options{}, nil)
	if err := p.Focus("搜尋"); err != nil {
		t.Fatal(err)
	}
	p.Type("PDF")
	p.Advance(time.Second)
	if p.HasText("docx") || p.HasText("github") || p.HasExactText("MCP 伺服器") || !p.HasExactText("pdf") {
		t.Errorf("filtered wrong: %q", p.Texts())
	}
	p.Type("zzz")
	p.Advance(time.Second)
	shows(t, p, "無結果")
}

func TestLoadingAndEmpty(t *testing.T) {
	p, _ := open(t, stub.Options{Delay: time.Hour, Page: "slow"}, nil)
	shows(t, p, "Loading")
	if p.HasText("沒有可用的代理") || p.HasText("目前沒有技能") {
		t.Errorf("loading shows as empty: %q", p.Texts())
	}
	p, _ = open(t, stub.Options{Empty: true}, nil)
	shows(t, p, "目前沒有技能或 MCP 伺服器可顯示。")
}

// The table waits for the servers too; React draws it without their section.
func TestWaitsForServers(t *testing.T) {
	recorded := stub.New(stub.Options{})
	held := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/agents/all/mcps" {
			<-r.Context().Done()
			return
		}
		recorded.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		held.CloseClientConnections()
		held.Close()
	})
	upstream, err := url.Parse(held.URL)
	if err != nil {
		t.Fatal(err)
	}
	// The delay only keeps Open from waiting for what never answers.
	p, _ := open(t, stub.Options{Upstream: upstream, Delay: time.Nanosecond}, nil)
	shows(t, p, "Loading")
	p.Advance(time.Second)
	if p.HasText("skill-creator") {
		t.Errorf("a table without the servers: %q", p.Texts())
	}
}

func TestReadFailureAndRetry(t *testing.T) {
	p, s := open(t, stub.Options{Broken: "agents/all/skills"}, nil)
	shows(t, p, "發生錯誤", "Request failed with status code 500", "重試")
	if p.HasText("目前沒有技能") {
		t.Error("a failed read shows as empty")
	}
	p.Stub.Set(stub.Options{})
	click(t, p, "重試")
	until(t, p, func() bool { return p.HasText("skill-creator") })
	if len(s.lines("GET agents/all/skills")) == 0 {
		t.Error("retry read nothing")
	}
}

func TestServersFailureKeepsSkills(t *testing.T) {
	p, _ := open(t, stub.Options{Broken: "agents/all/mcps"}, nil)
	shows(t, p, "skill-creator", "發生錯誤", "重試")
	p.Stub.Set(stub.Options{})
	click(t, p, "重試")
	until(t, p, func() bool { return p.HasText("playwright") && !p.HasText("發生錯誤") })
}

func TestProjectScope(t *testing.T) {
	p, s := open(t, stub.Options{}, func(prefs *store.Store) error {
		_, err := prefs.AddProject(logic.LocalConnectionID, "demo-app", "/Users/demo/demo-app")
		return err
	})
	click(t, p, "範圍")
	click(t, p, "demo-app")
	p.Settle(t)
	got := s.lines("GET agents/all/skills")
	if len(got) == 0 || !strings.Contains(got[len(got)-1], "project_root=%2FUsers%2Fdemo%2Fdemo-app") {
		t.Errorf("read %q", got)
	}
	if p.HasExactText("MCP 伺服器") || p.HasExactText("github") {
		t.Errorf("a project shows servers: %q", p.Texts())
	}
	click(t, p, cell("pdf", "Gemini CLI", false))
	until(t, p, func() bool { return len(s.lines("POST")) == 1 })
	if got := s.lines("POST")[0]; !strings.Contains(got, `"scope":"project","project_root":"/Users/demo/demo-app"`) {
		t.Errorf("sent %q", got)
	}
}

// Moving to another scope gives up on the removal being checked, and frees the
// cells at once.
func TestLeavingTheScopeForgetsTheCheck(t *testing.T) {
	p, s := open(t, stub.Options{}, func(prefs *store.Store) error {
		_, err := prefs.AddProject(logic.LocalConnectionID, "demo-app", "/Users/demo/demo-app")
		return err
	})
	check := make(chan struct{})
	s.mu.Lock()
	s.check, s.lists = check, map[string]string{"mcps/native": "[]"}
	s.mu.Unlock()
	click(t, p, cell("github", "Codex", true))
	until(t, p, func() bool { return len(s.lines("GET mcps/native")) == 1 })
	click(t, p, "範圍")
	click(t, p, "demo-app")
	until(t, p, func() bool { return !p.HasExactText("MCP 伺服器") && has(p, cell("pdf", "Gemini CLI", false)) })
	click(t, p, cell("pdf", "Gemini CLI", false))
	until(t, p, func() bool { return len(s.lines("POST")) == 1 })
	close(check)
	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		p.Advance(50 * time.Millisecond)
	}
	if got := s.lines("POST"); len(got) != 1 || !strings.Contains(got[0], `"name":"pdf"`) || p.HasText("移除「github」") {
		t.Errorf("sent %q, shows %q", got, p.Texts())
	}
}

func TestACheckThatFailsSaysWhatFailed(t *testing.T) {
	p, s := open(t, stub.Options{}, nil)
	s.mu.Lock()
	s.lists = map[string]string{"mcps/native": "not json"}
	s.mu.Unlock()
	click(t, p, cell("github", "Codex", true))
	until(t, p, func() bool { return p.HasText("更新覆蓋失敗,請再試一次。: ") })
	if got := s.lines("POST"); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}
