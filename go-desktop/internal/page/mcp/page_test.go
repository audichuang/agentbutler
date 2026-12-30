package mcp_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/mcp"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/pagetest"
	"github.com/audichuang/agentbutler/go-desktop/internal/store"
	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

// backend is aghub-api as a test scripts it: reads come from the stub's
// recordings, writes are recorded and answered by write.
type backend struct {
	mu    sync.Mutex
	calls []string
	write func(call string) (status int, body string)
	read  func(r *http.Request) (status int, body string, ok bool)
}

func (b *backend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		b.mu.Lock()
		read := b.read
		b.mu.Unlock()
		if read != nil {
			if status, body, ok := read(r); ok {
				answer(w, status, body)
				return
			}
		}
		stub.New(stub.Options{}).ServeHTTP(w, r)
		return
	}
	body, _ := io.ReadAll(r.Body)
	query := r.URL.Query()
	call := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1/")
	if len(query) > 0 {
		call += "?" + query.Encode()
	}
	if len(body) > 0 {
		call += " " + strings.TrimSpace(string(body))
	}
	b.mu.Lock()
	b.calls = append(b.calls, call)
	write := b.write
	b.mu.Unlock()
	status, out := http.StatusOK, "{}"
	if write != nil {
		status, out = write(call)
	}
	answer(w, status, out)
}

func answer(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	io.WriteString(w, body)
}

func (b *backend) sent() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.calls)
}

func (b *backend) script(write func(string) (int, string)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.write, b.calls = write, nil
}

type harness struct {
	pagetest.Page
	t   *testing.T
	api *backend
}

func open(t *testing.T, at string, b *backend, o stub.Options, prepare func(*store.Store) error) harness {
	t.Helper()
	if b != nil {
		server := httptest.NewServer(b)
		t.Cleanup(server.Close)
		o.Upstream, _ = url.Parse(server.URL)
	}
	return harness{pagetest.Open(t, at, mcp.View, o, prepare), t, b}
}

func (h harness) tr(key string, args ...any) string { return h.Env.T.T(key, args...) }

func (h harness) click(label string) {
	h.t.Helper()
	if err := h.Click(label); err != nil {
		h.t.Fatalf("%v\n%q", err, h.Texts())
	}
	h.Advance(time.Second)
}

// control presses the element named name that ok accepts: a field or a tag,
// whose name its label or the list's marks also carry.
func (h harness) control(name string, ok func(ui.AccessInfo) bool) {
	h.t.Helper()
	for _, a := range h.AccessAll() {
		if a.Name == name && ok(a) {
			h.ClickAt(ui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2})
			h.Advance(time.Second)
			return
		}
	}
	h.t.Fatalf("no control %q: %q", name, h.Texts())
}

func (h harness) tag(name string) {
	h.t.Helper()
	h.control(name, func(a ui.AccessInfo) bool { return a.Selectable || a.Role == ui.RoleCheckBox })
}

// button presses the button named name. A dialog titled like its button takes
// a Click on that name for itself.
func (h harness) button(name string) {
	h.t.Helper()
	ready := func(a ui.AccessInfo) bool { return a.Role == ui.RoleButton && !a.Disabled }
	// A dialog that reads again keeps its button off meanwhile.
	named := func(a ui.AccessInfo) bool { return a.Name == name && ready(a) }
	if !slices.ContainsFunc(h.AccessAll(), named) {
		h.until("button "+name, func() bool { return slices.ContainsFunc(h.AccessAll(), named) })
	}
	h.control(name, ready)
}

// field is what the text field named label holds.
func (h harness) field(label string) string {
	h.t.Helper()
	for _, a := range h.AccessAll() {
		if a.Name == label && a.Role == ui.RoleTextField {
			return a.Value
		}
	}
	h.t.Fatalf("no field %q: %q", label, h.Texts())
	return ""
}

func (h harness) into(label, text string) {
	h.t.Helper()
	h.control(label, func(a ui.AccessInfo) bool { return a.Role == ui.RoleTextField || a.Role == ui.RoleSearch })
	pagetest.SelectAll(h.Tester)
	h.Type(text)
	h.Advance(time.Second)
}

// down scrolls the panel to its foot, where the buttons of a long form are.
func (h harness) down() {
	h.Scroll(ui.Point{X: 800, Y: 400}, 0, 4000)
	h.Advance(time.Second)
}

// until advances the window until done, for what a write answers.
func (h harness) until(what string, done func() bool) {
	h.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		h.Advance(50 * time.Millisecond)
		if done() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("no %s: sent %q, shown %q", what, h.api.sent(), h.Texts())
}

func (h harness) shows(text string) {
	h.t.Helper()
	h.until(text, func() bool { return h.HasText(text) })
}

func (h harness) has(texts ...string) {
	h.t.Helper()
	for _, text := range texts {
		if !h.HasText(text) {
			h.t.Errorf("missing %q: %q", text, h.Texts())
		}
	}
}

// described checks what the check box named name tells of its state.
func (h harness) described(name string, texts ...string) {
	h.t.Helper()
	for _, a := range h.AccessAll() {
		if a.Name != name || a.Role != ui.RoleCheckBox {
			continue
		}
		for _, text := range texts {
			if !strings.Contains(a.Description, text) {
				h.t.Errorf("%s says %q, not %q", name, a.Description, text)
			}
		}
		return
	}
	h.t.Errorf("no check box %q", name)
}

func (h harness) lacks(texts ...string) {
	h.t.Helper()
	for _, text := range texts {
		if h.HasText(text) {
			h.t.Errorf("shows %q: %q", text, h.Texts())
		}
	}
}

func remote(transport api.TransportDto) string {
	return "/mcp?server=" + url.QueryEscape(logic.McpMergeKey(transport))
}

var context7 = api.TransportDto{Type: "streamable_http", URL: "https://mcp.context7.com/mcp", Headers: &map[string]string{
	"Authorization": "Bearer example-token-not-real", "X-Client": "aghub", "X-Region": "ap-northeast-1",
}}

const gitEnv = `{"GITHUB_HOST":"github.example.com","GITHUB_PERSONAL_ACCESS_TOKEN":"example-token-not-real","LOG_LEVEL":"info"}`

const gitArgs = `["-y","@modelcontextprotocol/server-github"]`

func project(p *store.Store) error {
	_, err := p.AddProject(logic.LocalConnectionID, "demo-app", "/Users/demo/demo-app")
	return err
}

func wantSent(t *testing.T, got []string, want ...string) {
	t.Helper()
	got = slices.Clone(got)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("sent\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestListSearchAndDetail(t *testing.T) {
	h := open(t, "/mcp", &backend{}, stub.Options{}, nil)
	h.has("github", "filesystem", "context7", "公司內部知識庫", "a-very-long-server-name",
		"npx -y @modelcontextprotocol/server-github", "GITHUB_HOST")
	// cursor is not available, and two env variables show before the rest.
	h.lacks("cursor-only", "LOG_LEVEL")
	h.click(h.tr("showMore", "count", 1))
	h.has("LOG_LEVEL")
	h.into(h.tr("searchServers"), "context")
	h.has(h.tr("mcpOutsideSearchResults"))
	h.lacks("filesystem")
	h.click(h.tr("clearSearch"))
	h.has("filesystem")
	h.lacks(h.tr("mcpOutsideSearchResults"))
	h.click("context7")
	h.has("(Streamable HTTP)", "https://mcp.context7.com/mcp", h.tr("headersCount", "count", 3), h.tr("disabled"))
	if got := h.Env.Router.Query("server"); got != logic.McpMergeKey(context7) {
		t.Errorf("?server= %q", got)
	}
	h.into(h.tr("searchServers"), "zzzz")
	h.has(h.tr("noServersMatch"))
}

func TestStates(t *testing.T) {
	empty := open(t, "/mcp", nil, stub.Options{Empty: true}, nil)
	empty.has(empty.tr("noServersInstalled"), empty.tr("mcpEmptyTitle"), empty.tr("mcpEmptyDescription"), empty.tr("addMcpServer"))
	empty.lacks(empty.tr("noServersMatch"), empty.tr("selectServer"))
	// A search without matches still says noServersMatch.
	empty.into(empty.tr("searchServers"), "zzzz")
	empty.has(empty.tr("noServersMatch"))

	// Servers exist, but none is selected: keep selectServer / orCreateNew, not the empty-page copy.
	unselected := open(t, "/mcp?server=missing", nil, stub.Options{}, nil)
	unselected.has(unselected.tr("selectServer"), unselected.tr("orCreateNew"), unselected.tr("addMcpServer"))
	unselected.lacks(unselected.tr("mcpEmptyTitle"))

	// No capable agent: still says noTargetAgents.
	noAgents := open(t, "/mcp", nil, stub.Options{Empty: true, Undetected: true}, nil)
	noAgents.has(noAgents.tr("noTargetAgents"))
	noAgents.lacks(noAgents.tr("mcpEmptyTitle"))

	failing := open(t, "/mcp", nil, stub.Options{Fail: true}, nil)
	failing.has(failing.tr("errorBoundaryTitle"))
	failing.lacks(failing.tr("noServersMatch"), failing.tr("noServersInstalled"))
	// The details start where a 448 column centered in the card does.
	var center, details float32
	for _, a := range failing.AccessAll() {
		if a.Name == failing.tr("retry") {
			center = a.Bounds.X + a.Bounds.W/2
		}
		if a.Name == failing.tr("errorBoundaryDetailsToggle") {
			details = a.Bounds.X
		}
	}
	if off := center - details - 224; off < -1 || off > 1 {
		t.Errorf("details at %v, the button's middle at %v", details, center)
	}
	failing.click(failing.tr("errorBoundaryDetailsToggle"))
	failing.has("status code 500")
	failing.Stub.Set(stub.Options{})
	failing.click(failing.tr("retry"))
	failing.Settle(t)
	failing.has("filesystem")

	loading := open(t, "/mcp", nil, stub.Options{Delay: time.Hour}, nil)
	loading.lacks(loading.tr("noServersMatch"), loading.tr("noServersInstalled"), loading.tr("selectServer"), loading.tr("mcpEmptyTitle"), loading.tr("errorBoundaryTitle"))

	// A refresh that fails keeps the list and says so.
	stale := open(t, "/mcp", nil, stub.Options{}, nil)
	stale.Stub.Set(stub.Options{Page: "mcp", Fail: true})
	stale.click(stale.tr("refreshServers"))
	stale.Settle(t)
	stale.has("filesystem", "status code 500", stale.tr("retry"))
}

// Empty-page copy ("尚無伺服器" / "還沒有 MCP 伺服器") appears only when no
// agent (not even a disabled/unavailable one) has a server and no config failed
// to read.
func TestEmptyStateOnlyWhenTrulyEmpty(t *testing.T) {
	t.Run("disabled agent has server", func(t *testing.T) {
		b := &backend{read: func(r *http.Request) (int, string, bool) {
			if strings.HasSuffix(r.URL.Path, "/agents/all/mcps") {
				return 200, `[{"name":"cursor-only","enabled":true,"transport":{"type":"stdio","command":"npx","timeout":null},"timeout":null,"source":"global","agent":"cursor"}]`, true
			}
			return 0, "", false
		}}
		h := open(t, "/mcp?server=missing", b, stub.Options{}, nil)
		h.has(h.tr("noServersMatch"), h.tr("selectServer"), h.tr("orCreateNew"))
		h.lacks(h.tr("noServersInstalled"), h.tr("mcpEmptyTitle"))
	})

	t.Run("unread config with empty server list", func(t *testing.T) {
		b := &backend{read: func(r *http.Request) (int, string, bool) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/agents/all/mcps"):
				return 200, `[]`, true
			case strings.HasSuffix(r.URL.Path, "/mcps/unread"):
				return 200, `[{"agent":"codex","path":"/Users/demo/.codex/config.toml","error":"TOML parse error"}]`, true
			}
			return 0, "", false
		}}
		h := open(t, "/mcp", b, stub.Options{}, nil)
		h.until("unread notice", func() bool { return h.HasText(h.tr("unreadMcpTitle", "agent", "Codex")) })
		h.has(h.tr("noServersMatch"), h.tr("selectServer"), h.tr("orCreateNew"))
		h.lacks(h.tr("noServersInstalled"), h.tr("mcpEmptyTitle"))
	})
}

// Servers of a config that cannot be read are missing from the list, which has
// to say so, until a refresh finds the file mended.
func TestUnreadConfigIsNamed(t *testing.T) {
	broken := true
	b := &backend{read: func(r *http.Request) (int, string, bool) {
		if !strings.HasSuffix(r.URL.Path, "/mcps/unread") {
			return 0, "", false
		}
		if !broken {
			return 200, "[]", true
		}
		return 200, `[{"agent":"codex","path":"/Users/demo/.codex/config.toml","error":"TOML parse error at line 8, column 20"}]`, true
	}}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	title := h.tr("unreadMcpTitle", "agent", "Codex")
	h.until("the notice", func() bool { return h.HasText(title) })
	h.has("filesystem", "/Users/demo/.codex/config.toml", "line 8, column 20")
	b.mu.Lock()
	broken = false
	b.mu.Unlock()
	h.click(h.tr("refreshServers"))
	h.until("the notice to go", func() bool { return !h.HasText(title) })
}

func TestStarAndCopy(t *testing.T) {
	var prefs *store.Store
	h := open(t, "/mcp", &backend{}, stub.Options{}, func(p *store.Store) error { prefs = p; return nil })
	h.click("filesystem")
	h.click(h.tr("starServer"))
	h.has("filesystem")
	stars, err := prefs.StarredMCPs()
	if err != nil || len(stars) != 1 || !strings.Contains(stars[0], "server-filesystem") {
		t.Fatalf("starred %q, %v", stars, err)
	}
	// Starred servers come first.
	if texts := h.Texts(); slices.Index(texts, "filesystem") > slices.Index(texts, "github") {
		t.Errorf("order %q", texts)
	}
	h.click(h.tr("unstarServer"))
	h.click(h.tr("copyConfig"))
	h.has(h.tr("copied"), h.tr("copyConfigSuccess"))
	if got := h.Clipboard(); !strings.Contains(got, `"mcpServers"`) || !strings.Contains(got, `"filesystem"`) {
		t.Errorf("clipboard %s", got)
	}
	h.Advance(3 * time.Second)
	h.until("the copy button", func() bool { return !h.HasText(h.tr("copied")) })
	h.FailClipboard(errors.New("denied"))
	h.click(h.tr("copyConfig"))
	h.has(h.tr("copyConfigError"))
}

func TestCreate(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("addMcpServer"))
	h.click(h.tr("manualCreation"))
	h.click(h.tr("create"))
	h.has(h.tr("validationNameRequired"), h.tr("validationCommandRequired"))
	wantSent(t, b.sent())

	h.into(h.tr("name"), "  fs-two ")
	h.into(h.tr("command"), "npx")
	h.into(h.tr("args"), `-y "my server"`)
	h.lacks(h.tr("validationNameRequired"))
	// A timeout hidden under "advanced" opens it to say what is wrong.
	h.click(h.tr("advanced"))
	h.into(h.tr("timeout"), "-3")
	h.click(h.tr("advanced"))
	h.click(h.tr("create"))
	h.has(h.tr("validationTimeoutPositiveInteger"))
	h.into(h.tr("timeout"), "45")
	h.tag("Codex")

	b.script(func(string) (int, string) {
		return 200, `{"success_count":1,"failed_count":1,"results":[{"agent":"claude","ok":true},{"agent":"codex","ok":false,"error":"Resource already exists: MCP server 'x'"}]}`
	})
	h.click(h.tr("create"))
	h.shows(h.tr("batchCreateSucceededOn", "agents", "claude"))
	h.has(h.tr("batchCreateFailedOn", "failures", "codex: "+h.tr("resourceExists")))
	body := func(agents string) string {
		return `POST mcps/batch?scope=global {"agents":` + agents + `,"mcp":{"name":"fs-two","transport":{"type":"stdio","command":"npx","args":["-y","my server"],"env":null,"timeout":45},"timeout":45}}`
	}
	wantSent(t, b.sent(), body(`["claude","codex"]`))

	b.script(func(string) (int, string) { return 500, `{"error":"disk full","code":"INTERNAL"}` })
	h.click(h.tr("create"))
	h.shows(h.tr("createError", "error", "disk full"))
	// Only the refused agent is tried again, and nothing typed is lost.
	wantSent(t, b.sent(), body(`["codex"]`))
	if got := h.field(h.tr("name")); got != "  fs-two " {
		t.Errorf("the name is %q", got)
	}

	b.script(func(string) (int, string) {
		return 200, `{"success_count":1,"failed_count":0,"results":[{"agent":"codex","ok":true}]}`
	})
	h.click(h.tr("create"))
	h.until("the panel to close", func() bool { return !h.HasText(h.tr("createMcpServer")) })
	want := logic.McpMergeKey(api.TransportDto{Type: "stdio", Command: "npx", Args: []string{"-y", "my server"}})
	if got := h.Env.Router.Query("server"); got != want {
		t.Errorf("selected %q, want %q", got, want)
	}
}

func TestCreatePendingAndRemote(t *testing.T) {
	release := make(chan struct{})
	b := &backend{write: func(string) (int, string) {
		<-release
		return 200, `{"success_count":1,"failed_count":0,"results":[{"agent":"claude","ok":true}]}`
	}}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("addMcpServer"))
	h.click(h.tr("manualCreation"))
	h.into(h.tr("name"), "docs")
	h.control(h.tr("transportType"), func(a ui.AccessInfo) bool { return a.Role == ui.RolePopUpButton || a.Role == ui.RoleComboBox })
	h.click("sse")
	h.into("URL", "ftp://example")
	h.click(h.tr("create"))
	h.has(h.tr("validationUrlProtocol"))
	h.into("URL", "https://example.test/sse")
	h.into(h.tr("httpHeaderEditor.keyPlaceholder"), "X-Key")
	h.click(h.tr("create"))
	h.has(h.tr("validationValueRequired"))
	h.into(h.tr("httpHeaderEditor.valuePlaceholder"), "1")
	h.click(h.tr("create"))
	h.shows(h.tr("creating"))
	h.click(h.tr("creating"))
	close(release)
	h.until("the panel to close", func() bool { return !h.HasText(h.tr("createMcpServer")) })
	wantSent(t, b.sent(), `POST mcps/batch?scope=global {"agents":["claude"],"mcp":{"name":"docs","transport":{"type":"sse","url":"https://example.test/sse","headers":{"X-Key":"1"},"timeout":null},"timeout":null}}`)
}

// React also refuses to send for a pair of the transport that is not shown,
// with nothing on screen to say why.
func TestHiddenPairsDoNotBlock(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("addMcpServer"))
	h.click(h.tr("manualCreation"))
	h.into(h.tr("name"), "docs")
	h.into(h.tr("envEditor.keyPlaceholder"), "HALF")
	h.control(h.tr("transportType"), func(a ui.AccessInfo) bool { return a.Role == ui.RolePopUpButton || a.Role == ui.RoleComboBox })
	h.click("sse")
	h.into("URL", "https://example.test/sse")
	h.click(h.tr("create"))
	h.until("a request", func() bool { return len(b.sent()) == 1 })
}

func TestEnvFromClipboard(t *testing.T) {
	h := open(t, "/mcp", &backend{}, stub.Options{}, nil)
	h.click(h.tr("addMcpServer"))
	h.click(h.tr("manualCreation"))
	h.SetClipboard("nothing here")
	h.click(h.tr("envEditor.importFromClipboard"))
	h.has(h.tr("unknownError"))
	h.SetClipboard("# keys\nexport TOKEN=\"a b\"\n  export HOST=example.test # prod\n")
	h.click(h.tr("envEditor.importFromClipboard"))
	var got []string
	for _, a := range h.AccessAll() {
		if a.Role == ui.RoleTextField && (a.Name == h.tr("envEditor.keyPlaceholder") || a.Name == h.tr("envEditor.valuePlaceholder")) {
			got = append(got, a.Value)
		}
	}
	if want := []string{"TOKEN", "a b", "HOST", "example.test"}; !slices.Equal(got, want) {
		t.Errorf("pairs %q, want %q", got, want)
	}
}

// React names the first refusal alone.
func TestEveryRefusalIsNamed(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	b.script(func(call string) (int, string) {
		if strings.Contains(call, " agents/codex/") {
			return 403, `{"error":"read only","code":"INTERNAL"}`
		}
		return 500, `{"error":"disk full","code":"INTERNAL"}`
	})
	h.click(h.tr("deleteTooltip"))
	h.button(h.tr("deleteMcpServer"))
	h.shows("claude: disk full\ncodex: read only")

	// A page of its own: the toast stands over the form's button.
	h = open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("editTooltip"))
	h.down()
	h.click(h.tr("save"))
	h.shows(h.tr("saveError", "error", "claude: disk full; codex: read only"))
}

func TestEdit(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("editTooltip"))
	h.has(h.tr("editMcpServer"), h.tr("changeWillApplyToAgents", "count", 2, "agents", "Claude, Codex"))
	if got := h.field(h.tr("args")); got != "-y @modelcontextprotocol/server-github" {
		t.Errorf("args %q", got)
	}
	h.into(h.tr("name"), "gh")
	b.script(func(call string) (int, string) {
		if strings.HasPrefix(call, "PUT agents/codex/") {
			return 409, `{"error":"name taken","code":"RESOURCE_EXISTS"}`
		}
		return 200, `{}`
	})
	h.down()
	h.click(h.tr("save"))
	h.shows(h.tr("saveError", "error", "codex: "+h.tr("resourceExists")))
	body := `{"name":"gh","transport":{"type":"stdio","command":"npx","args":` + gitArgs + `,"env":` + gitEnv + `,"timeout":null},"enabled":null,"timeout":null}`
	wantSent(t, b.sent(),
		"PUT agents/claude/mcps/github?scope=global "+body,
		"PUT agents/codex/mcps/github?scope=global "+body)

	// The saved one is not renamed again.
	b.script(nil)
	h.down()
	h.click(h.tr("save"))
	h.until("the panel to close", func() bool { return !h.HasText(h.tr("editMcpServer")) })
	wantSent(t, b.sent(), "PUT agents/codex/mcps/github?scope=global "+body)
}

// A README gives the whole line, and it was saved as the name of a program.
func TestAWholeLineAsTheCommand(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("editTooltip"))
	h.into(h.tr("command"), "npx -y 'my pkg'")
	h.into(h.tr("args"), "--port 1")
	h.down()
	h.click(h.tr("save"))
	h.until("the panel to close", func() bool { return !h.HasText(h.tr("editMcpServer")) })
	for _, call := range b.sent() {
		if !strings.Contains(call, `"command":"npx","args":["-y","my pkg","--port","1"]`) {
			t.Error(call)
		}
	}
	isFile := func(path string) bool { return path == "/usr/bin/node" || path == "/My App/run" }
	for in, want := range map[string][2]string{
		"/Applications/My App/bin/srv":   {"/Applications/My App/bin/srv", "a"},
		`C:\Program Files\x.exe`:         {`C:\Program Files\x.exe`, "a"},
		"/opt/homebrew/bin/npx -y pkg":   {"/opt/homebrew/bin/npx", "-y pkg a"},
		"/Applications/My App/x --foo b": {"/Applications/My App/x", "--foo b a"},
		"/usr/bin/node server.js":        {"/usr/bin/node", "server.js a"},
		"/My App/run it":                 {"/My App/run", "it a"},
		`"/Applications/My App/x" --b c`: {"/Applications/My App/x", "--b c a"},
		`"/Applications/My App/x"`:       {"/Applications/My App/x", "a"},
	} {
		if command, args := logic.SplitCommand(in, "a", isFile); command != want[0] || args != want[1] {
			t.Errorf("%q became %q %q", in, command, args)
		}
	}
}

// Claude and Copilot share a project's .mcp.json: the first rename is both's, and
// the second finds the old name gone. A server that really went still fails.
func TestRenameInASharedFile(t *testing.T) {
	for _, shared := range []bool{true, false} {
		b := &backend{}
		h := open(t, "/mcp", b, stub.Options{}, nil)
		h.click(h.tr("editTooltip"))
		h.into(h.tr("name"), "gh")
		b.mu.Lock()
		b.read = func(r *http.Request) (int, string, bool) {
			if !strings.HasSuffix(r.URL.Path, "/agents/codex/mcps/gh") {
				return 0, "", false
			}
			if !shared {
				return 404, `{"error":"not found","code":"RESOURCE_NOT_FOUND"}`, true
			}
			return 200, `{"name":"gh","enabled":true,"transport":{"type":"stdio","command":"npx","args":[]},"agent":"codex"}`, true
		}
		b.mu.Unlock()
		b.script(func(call string) (int, string) {
			if strings.HasPrefix(call, "PUT agents/codex/") {
				return 404, `{"error":"not found","code":"RESOURCE_NOT_FOUND"}`
			}
			return 200, "{}"
		})
		h.down()
		h.click(h.tr("save"))
		if shared {
			h.until("the panel to close", func() bool { return !h.HasText(h.tr("editMcpServer")) })
			continue
		}
		h.until("the failure", func() bool {
			return slices.ContainsFunc(h.Texts(), func(s string) bool { return strings.Contains(s, "codex: ") })
		})
	}
}

// What another program wrote while the form was open is not undone.
func TestEditChangedElsewhere(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("editTooltip"))
	b.mu.Lock()
	b.read = func(r *http.Request) (int, string, bool) {
		return 200, `{"name":"github","enabled":true,"transport":{"type":"stdio","command":"uvx","args":[]},"agent":"codex"}`,
			strings.HasSuffix(r.URL.Path, "/agents/codex/mcps/github")
	}
	b.mu.Unlock()
	h.down()
	h.click(h.tr("save"))
	h.shows(h.tr("changedElsewhere"))
	wantSent(t, b.sent())
}

// The sidebar's link leaves the address without a server: the row marked must be
// the one the right side then shows, not the last one clicked.
func TestTheMarkedRowIsTheOneShown(t *testing.T) {
	h := open(t, "/mcp", &backend{}, stub.Options{}, nil)
	h.click("playwright")
	h.Env.Go("/mcp")
	h.Advance(time.Second)
	var marked []string
	for _, a := range h.AccessAll() {
		if a.Selected || a.Checked {
			marked = append(marked, a.Name)
		}
	}
	if len(marked) != 1 || !strings.Contains(marked[0], "github") {
		t.Errorf("marked %q", marked)
	}
}

func TestImport(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("addMcpServer"))
	h.click(h.tr("importFromJson"))
	h.click(h.tr("parseAndImport"))
	h.has(h.tr("validationJsonRequired"))
	h.into(h.tr("jsonConfig"), "{oops")
	h.click(h.tr("parseAndImport"))
	h.has(h.tr("invalidJson"))
	h.into(h.tr("jsonConfig"), `{"mcpServers":{}}`)
	h.lacks(h.tr("invalidJson"))
	h.click(h.tr("parseAndImport"))
	h.has(h.tr("parseError"))
	// React sends it on, for the server to refuse.
	h.into(h.tr("jsonConfig"), `{"mcpServers":{"a":{"command":"a","timeout":1.5}}}`)
	h.click(h.tr("parseAndImport"))
	h.has(h.tr("parseError"))
	h.into(h.tr("jsonConfig"), `{"mcpServers":{"zeta":{"url":"https://z.test/mcp","type":"http","timeout":5}}}`)
	h.click(h.tr("parseAndImport"))
	h.has(h.tr("confirmImport"), "zeta", "streamable_http", "https://z.test/mcp")
	h.tag("Codex")
	b.script(func(call string) (int, string) {
		if strings.HasPrefix(call, "POST agents/codex/") {
			return 409, `{"error":"already exists","code":"RESOURCE_EXISTS"}`
		}
		return 200, `{}`
	})
	h.click(h.tr("confirm"))
	h.shows(h.tr("batchCreateFailedOn", "failures", "codex: "+h.tr("resourceExists")))
	h.has(h.tr("batchCreateSucceededOn", "agents", "claude"))
	body := `{"name":"zeta","transport":{"type":"streamable_http","url":"https://z.test/mcp","headers":null,"timeout":5},"timeout":5}`
	wantSent(t, b.sent(),
		"POST agents/claude/mcps?scope=global "+body,
		"POST agents/codex/mcps?scope=global "+body)
	b.script(nil)
	h.click(h.tr("confirm"))
	h.until("the panel to close", func() bool { return !h.HasText(h.tr("parseAndImport")) })
	wantSent(t, b.sent(), "POST agents/codex/mcps?scope=global "+body)
}

// Every server of the text is imported, in its order; trying again sends only what
// was refused.
func TestImportSeveral(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("addMcpServer"))
	h.click(h.tr("importFromJson"))
	h.into(h.tr("jsonConfig"), `{"mcpServers":{"zeta":{"url":"https://z.test/mcp","type":"http"},"alpha":{"command":"a"}}}`)
	h.click(h.tr("parseAndImport"))
	h.has("zeta (streamable_http): https://z.test/mcp", "alpha (stdio): a")
	b.script(func(call string) (int, string) {
		if strings.Contains(call, `"name":"alpha"`) {
			return 409, `{"error":"already exists","code":"RESOURCE_EXISTS"}`
		}
		return 200, `{}`
	})
	h.click(h.tr("confirm"))
	h.shows("alpha: " + h.tr("resourceExists"))
	if sent := b.sent(); len(sent) != 2 || !strings.Contains(sent[0], `"name":"zeta"`) || !strings.Contains(sent[1], `"name":"alpha"`) {
		t.Errorf("sent %q", sent)
	}
	b.script(nil)
	h.click(h.tr("confirm"))
	h.until("the panel to close", func() bool { return !h.HasText(h.tr("parseAndImport")) })
	if sent := b.sent(); len(sent) != 1 || !strings.Contains(sent[0], `"name":"alpha"`) {
		t.Errorf("sent again %q", sent)
	}
}

func TestDelete(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("deleteTooltip"))
	h.has(h.tr("deleteMcpMultipleConfirm", "name", "github", "count", 2, "agents", "Claude, Codex"))
	b.script(func(call string) (int, string) {
		if strings.HasPrefix(call, "DELETE agents/codex/") {
			return 403, `{"error":"read only","code":"INTERNAL"}`
		}
		return 200, `{}`
	})
	h.button(h.tr("deleteMcpServer"))
	h.shows("codex: read only")
	h.has(h.tr("deleteMcpError"), h.tr("cancel"))
	wantSent(t, b.sent(),
		"DELETE agents/claude/mcps/github?agents=claude%2Ccodex&confirm=true&scope=global",
		"DELETE agents/codex/mcps/github?agents=codex%2Cclaude&confirm=true&scope=global")
	b.script(nil)
	h.button(h.tr("deleteMcpServer"))
	h.shows(h.tr("deleteMcpSuccess"))
}

// As in React, a write to a group reaches the copies of agents that are not
// usable too (cursor here), though no chip shows them.
func TestHiddenAgentsAreWrittenToo(t *testing.T) {
	server := func(agent string) string {
		return `{"name":"s","enabled":true,"transport":{"type":"stdio","command":"npx","timeout":null},"timeout":null,"source":"global","agent":"` + agent + `"}`
	}
	b := &backend{read: func(r *http.Request) (int, string, bool) {
		if !strings.HasSuffix(r.URL.Path, "/mcps") {
			return 0, "", false
		}
		return 200, "[" + server("claude") + "," + server("cursor") + "]", true
	}}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.lacks("Cursor")
	deletes := []string{
		"DELETE agents/claude/mcps/s?agents=claude%2Ccursor&confirm=true&scope=global",
		"DELETE agents/cursor/mcps/s?agents=cursor%2Cclaude&confirm=true&scope=global",
	}

	h.click(h.tr("deleteTooltip"))
	h.has(h.tr("deleteMcpMultipleConfirm", "name", "s", "count", 2, "agents", "Claude, Cursor"))
	h.button(h.tr("deleteMcpServer"))
	h.shows(h.tr("deleteMcpSuccess"))
	wantSent(t, b.sent(), deletes...)

	h.click(h.tr("editTooltip"))
	h.has(h.tr("changeWillApplyToAgents", "count", 2, "agents", "Claude, Cursor"))
	b.script(nil)
	h.down()
	h.click(h.tr("save"))
	h.until("the panel to close", func() bool { return !h.HasText(h.tr("editMcpServer")) })
	body := `{"name":null,"transport":{"type":"stdio","command":"npx","args":[],"env":null,"timeout":null},"enabled":null,"timeout":null}`
	wantSent(t, b.sent(),
		"PUT agents/claude/mcps/s?scope=global "+body,
		"PUT agents/cursor/mcps/s?scope=global "+body)

	b.script(nil)
	h.click(h.tr("multiSelect"))
	h.click("s")
	h.has("已選 1")
	h.click(h.tr("deleteSelected"))
	h.button(h.tr("deleteSelected"))
	h.until("the bar to close", func() bool { return !h.HasText("已選 1") })
	wantSent(t, b.sent(), deletes...)
}

func TestManageAgents(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp?server="+url.QueryEscape(logic.McpMergeKey(context7)), b, stub.Options{}, nil)
	h.click(h.tr("manageAgents"))
	title := h.tr("manageAgentsOf", "name", "context7")
	h.has(title, h.tr("alreadyAdded"), h.tr("unconfigured"))
	h.click(h.tr("applyChanges"))
	wantSent(t, b.sent())
	h.tag("Claude Code")
	h.has("+ " + h.tr("adding"))
	b.script(func(string) (int, string) {
		return 200, `{"success_count":0,"failed_count":1,"results":[{"agent":"claude","scope":"global","project_root":null,"action":"copy","success":false,"ok":false,"already_present":false,"error":"permission denied"}]}`
	})
	h.click(h.tr("applyChanges"))
	h.shows(h.tr("agentAddFailedReason", "reason", "permission denied"))
	h.has(h.tr("agentChangesFailed", "success", 0, "failed", 1))
	h.described("Claude Code", h.tr("agentAddFailed"), "permission denied")
	h.described("Codex", h.tr("alreadyAdded"))
	request := `POST mcps/reconcile {"source":{"agent":"codex","scope":"global","project_root":null,"name":"context7"},"added":["claude"],"removed":null,"confirm":true}`
	wantSent(t, b.sent(), request)
	b.script(func(string) (int, string) { return 200, `{"success_count":1,"failed_count":0,"results":[]}` })
	h.click(h.tr("applyChanges"))
	h.shows(h.tr("agentChangesApplied", "count", 1))
	h.until("the dialog to close", func() bool { return !h.HasText(title) })
	wantSent(t, b.sent(), request)
}

// Taking a server from an agent loses what only that agent's entry has.
func TestManageAgentsAsksBeforeLosingFields(t *testing.T) {
	b := &backend{}
	b.read = func(r *http.Request) (int, string, bool) {
		return 200, `[{"agent":"codex","name":"github"}]`, strings.HasSuffix(r.URL.Path, "/mcps/native")
	}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click("github")
	h.click(h.tr("manageAgents"))
	h.tag("Codex")
	h.click(h.tr("applyChanges"))
	title := h.tr("coverageRemoveOwnTitle", "resource", "github", "agent", "Codex")
	h.shows(title)
	wantSent(t, b.sent())
	h.button(h.tr("remove"))
	h.until("the write", func() bool { return len(b.sent()) == 1 })
}

// So does taking several at once, which only said how many.
func TestBulkNamesWhatIsLost(t *testing.T) {
	b := &backend{}
	answer := 200
	b.read = func(r *http.Request) (int, string, bool) {
		if !strings.HasSuffix(r.URL.Path, "/mcps/native") {
			return 0, "", false
		}
		if answer != 200 {
			return answer, `{"error":"disk on fire"}`, true
		}
		return 200, `[{"agent":"claude","name":"github"},{"agent":"claude","name":"filesystem"},{"agent":"codex","name":"github"},{"agent":"claude","name":"playwright"}]`, true
	}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("multiSelect"))
	h.click("github")
	h.click("filesystem")
	h.click(h.tr("bulkManageMcpAgents"))
	h.tag("Claude Code")
	h.click(h.tr("bulkAgentsApply"))
	// Not playwright, which was not chosen, nor Codex, whose box was left alone.
	h.shows(h.tr("bulkMcpAgentsConfirmRemoveBody", "count", 2, "agents", "Claude Code") + "\n\ngithub, filesystem: " + h.tr("coverageRemoveOwnBody", "agent", "Claude Code"))
	wantSent(t, b.sent())
	h.button(h.tr("cancel"))

	// Unread is not "nothing is lost": nothing is written then.
	b.mu.Lock()
	answer = 500
	b.mu.Unlock()
	h.click(h.tr("bulkAgentsApply"))
	h.shows("disk on fire")
	h.lacks(h.tr("bulkAgentsConfirmRemoveTitle"))
	wantSent(t, b.sent())

	b.mu.Lock()
	answer = 200
	b.mu.Unlock()
	h.click(h.tr("bulkAgentsApply"))
	h.shows(h.tr("bulkAgentsConfirmRemoveTitle"))
	h.button(h.tr("bulkAgentsApply"))
	h.until("the writes", func() bool { return len(b.sent()) == 2 })
}

// One row for two names hid what a removal or a rename would also touch.
func TestOneRowPerName(t *testing.T) {
	list := `[` + strings.Join([]string{
		`{"name":"work","enabled":true,"transport":{"type":"stdio","command":"node","args":["a","b"]},"source":"global","agent":"claude"}`,
		`{"name":"home","enabled":true,"transport":{"type":"stdio","command":"node","args":["a","b"]},"source":"global","agent":"claude"}`,
		`{"name":"home","enabled":true,"transport":{"type":"stdio","command":"node","args":["a","b"]},"source":"global","agent":"codex"}`,
		`{"name":"work","enabled":true,"transport":{"type":"stdio","command":"node","args":["b","a"]},"source":"global","agent":"codex"}`,
	}, ",") + `]`
	b := &backend{read: func(r *http.Request) (int, string, bool) {
		return 200, list, strings.HasSuffix(r.URL.Path, "/agents/all/mcps")
	}}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click("home")
	h.click(h.tr("deleteMcpServer"))
	h.has(h.tr("deleteMcpMultipleConfirm", "name", "home", "count", 2, "agents", "Claude, Codex"))
	h.button(h.tr("deleteMcpServer"))
	h.until("the removals", func() bool { return len(b.sent()) == 2 })
	for _, call := range b.sent() {
		if !strings.Contains(call, "/mcps/home?") {
			t.Error(call)
		}
	}
}

func TestTransfer(t *testing.T) {
	b := &backend{}
	broken := true
	b.read = func(r *http.Request) (int, string, bool) {
		if r.URL.Query().Get("scope") != "project" {
			return 0, "", false
		}
		if broken {
			return 500, `{"error":"cannot read the project","code":"INTERNAL"}`, true
		}
		return 200, `[{"name":"github","enabled":true,"transport":{"type":"stdio","command":"npx","timeout":null},"timeout":null,"source":"project","agent":"claude"}]`, true
	}
	h := open(t, "/mcp", b, stub.Options{}, project)
	h.click(h.tr("transfer"))
	h.click(h.tr("selectScopePlaceholder"))
	h.click("demo-app")
	// Not being able to read the destination is not "nothing is there".
	h.shows("cannot read the project")
	h.lacks(h.tr("unconfigured"))
	b.mu.Lock()
	broken = false
	b.mu.Unlock()
	h.click(h.tr("retry"))
	h.shows(h.tr("alreadyAdded"))
	h.tag("Codex")
	h.has("+ " + h.tr("adding"))
	// A request that fails as a whole is said on the rows too; React leaves them
	// spinning.
	b.script(func(string) (int, string) { return 500, `{"error":"disk full","code":"INTERNAL"}` })
	h.button(h.tr("transfer"))
	h.shows("disk full")
	// The toast and Codex's row.
	rowMsg := h.tr("agentAddFailedReason", "reason", "disk full")
	var toastHit, rowHit int
	for _, text := range h.Texts() {
		if text == "disk full" {
			toastHit++
		}
		if text == rowMsg {
			rowHit++
		}
	}
	if toastHit == 0 || rowHit == 0 {
		t.Errorf("toast=%d row=%d: %q", toastHit, rowHit, h.Texts())
	}
	b.sent()
	b.script(func(string) (int, string) {
		return 200, `{"success_count":1,"failed_count":0,"results":[]}`
	})
	h.button(h.tr("transfer"))
	h.shows(h.tr("transferApplied", "count", 1))
	wantSent(t, b.sent(), `POST mcps/transfer {"source":{"agent":"claude","scope":"global","project_root":null,"name":"github"},"destinations":[{"agent":"codex","scope":"project","project_root":"/Users/demo/demo-app"}]}`)
}

// What is typed while the list loads stays, and so does the focus.
func TestSearchStaysThroughLoading(t *testing.T) {
	h := open(t, "/mcp", nil, stub.Options{Delay: time.Second}, nil)
	h.lacks("filesystem")
	search := h.tr("searchServers")
	if err := h.Focus(search); err != nil {
		t.Fatal(err)
	}
	h.Type("file")
	h.Settle(t)
	h.has("filesystem")
	h.lacks("context7")
	if !h.Focused(search) {
		t.Error("the answer took the focus from the search field")
	}
}

// In the mode a row says whether it is chosen, not whether it is on show, and
// the bar tells of those a search hides.
func TestChosenAndHidden(t *testing.T) {
	h := open(t, "/mcp", nil, stub.Options{}, nil)
	h.click("playwright")
	h.click(h.tr("multiSelect"))
	h.click("github")
	h.click("filesystem")
	for name, want := range map[string]bool{"github": true, "filesystem": true, "playwright": false} {
		row, ok := h.AccessByRole(ui.RoleButton, name)
		if !ok || row.Checked != want {
			t.Errorf("%s: a row %v, chosen %v, want %v", name, ok, row.Checked, want)
		}
	}
	if err := h.Focus(h.tr("searchServers")); err != nil {
		t.Fatal(err)
	}
	h.Type("github")
	h.Advance(time.Second)
	h.has(h.tr("selectedCountHidden", "count", 2, "hidden", 1))
}

func TestBulk(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click("playwright")
	h.click(h.tr("multiSelect"))
	h.click("github")
	h.click("filesystem")
	h.has("已選 2") // not playwright, which was on show

	h.click(h.tr("bulkManageMcpAgents"))
	h.has(h.tr("bulkManageMcpAgentsHint", "count", 2), "2/2", "1/2")
	// codex has one of the two: checking it adds the other.
	h.tag("Codex")
	b.script(func(string) (int, string) { return 200, `{"success_count":1,"failed_count":0,"results":[]}` })
	h.click(h.tr("bulkAgentsApply"))
	h.shows(h.tr("bulkMcpAgentsDone", "count", 1))
	wantSent(t, b.sent(), `POST mcps/reconcile {"source":{"agent":"claude","scope":"global","project_root":null,"name":"filesystem"},"added":["codex"],"removed":null,"confirm":true}`)

	// Removing asks first, and a refusal says why.
	h.click(h.tr("bulkManageMcpAgents"))
	h.tag("Claude Code")
	b.script(func(string) (int, string) { return 409, `{"error":"read from the shared master","code":"INVALID"}` })
	h.click(h.tr("bulkAgentsApply"))
	h.shows(h.tr("bulkMcpAgentsConfirmRemoveBody", "count", 2, "agents", "Claude Code"))
	wantSent(t, b.sent())
	h.button(h.tr("bulkAgentsApply"))
	h.shows(h.tr("bulkAgentsSomeFailed", "success", 0, "failed", 2))
	h.has("read from the shared master")
	if got := b.sent(); len(got) != 2 {
		t.Errorf("sent %q", got)
	}

	// So does an agent refused within an answer of 200.
	h.click(h.tr("bulkManageMcpAgents"))
	h.tag("Codex")
	b.script(func(string) (int, string) {
		return 200, `{"success_count":0,"failed_count":1,"results":[{"agent":"codex","success":false,"error":"config is read-only"}]}`
	})
	h.click(h.tr("bulkAgentsApply"))
	h.shows("codex: config is read-only")
	h.has(h.tr("bulkAgentsSomeFailed", "success", 0, "failed", 1))

	b.script(func(call string) (int, string) {
		if strings.Contains(call, "filesystem") {
			return 423, `{"error":"busy","code":"INTERNAL"}`
		}
		return 200, `{}`
	})
	h.click(h.tr("deleteSelected"))
	h.has(h.tr("bulkDeleteMcpConfirm", "count", 2))
	h.button(h.tr("deleteSelected"))
	h.shows(h.tr("bulkDeleteFailedItems", "count", 1, "items", "filesystem (claude): busy"))
	wantSent(t, b.sent(),
		"DELETE agents/claude/mcps/filesystem?confirm=true&scope=global",
		"DELETE agents/claude/mcps/github?agents=claude%2Ccodex&confirm=true&scope=global",
		"DELETE agents/codex/mcps/github?agents=codex%2Cclaude&confirm=true&scope=global")
	b.script(nil)
	h.button(h.tr("deleteSelected"))
	h.until("the bar to close", func() bool { return !h.HasText("已選 2") })
	if len(b.sent()) != 3 {
		t.Errorf("sent %q", b.sent())
	}
}

// pass lets d of real time go by with the window running.
func (h harness) pass(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		h.Advance(50 * time.Millisecond)
	}
}

// moveTo is what connections.Manager does as a connection changes.
func (h harness) moveTo(b *backend) {
	server := httptest.NewServer(b)
	h.t.Cleanup(server.Close)
	h.Env.Switch("other")
	h.Env.Serve(api.New(server.URL + "/api/v1"))
}

// What was confirmed for one host must not go on at another.
func TestAHostLeftBehindGetsTheRest(t *testing.T) {
	for name, start := range map[string]func(h harness){
		"bulk delete": func(h harness) {
			h.click(h.tr("deleteSelected"))
			h.button(h.tr("deleteSelected"))
		},
		"bulk agents": func(h harness) {
			h.click(h.tr("bulkManageMcpAgents"))
			h.tag("Claude Code")
			h.click(h.tr("bulkAgentsApply"))
			h.shows(h.tr("bulkAgentsConfirmRemoveTitle"))
			h.button(h.tr("bulkAgentsApply"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			release := make(chan struct{})
			first, second := &backend{}, &backend{}
			first.write = func(string) (int, string) {
				<-release
				return 403, `{"error":"gone"}`
			}
			h := open(t, "/mcp", first, stub.Options{}, nil)
			h.click(h.tr("multiSelect"))
			h.click("github")
			h.click("filesystem")
			start(h)
			h.until("the first write", func() bool { return len(first.sent()) > 0 })
			h.pass(300 * time.Millisecond)
			h.moveTo(second)
			close(release)
			h.pass(2 * time.Second)
			if len(first.sent()) < 2 {
				t.Errorf("the first host was sent only %q", first.sent())
			}
			if got := second.sent(); len(got) != 0 {
				t.Errorf("the other host was sent %q", got)
			}
		})
	}
}

// held answers /mcps/native only once release is closed.
func held(b *backend, release chan struct{}) {
	b.read = func(r *http.Request) (int, string, bool) {
		if !strings.HasSuffix(r.URL.Path, "/mcps/native") {
			return 0, "", false
		}
		<-release
		return 200, "[]", true
	}
}

// A dialog closed while its check runs has given up on what it was asked.
func TestClosedBulkManageIsForgotten(t *testing.T) {
	release := make(chan struct{})
	b := &backend{}
	held(b, release)
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("multiSelect"))
	h.click("github")
	h.click("filesystem")
	h.click(h.tr("bulkManageMcpAgents"))
	h.tag("Claude Code")
	h.click(h.tr("bulkAgentsApply"))
	h.button(h.tr("menu.close"))
	h.until("the dialog to close", func() bool { return !h.HasText(h.tr("bulkManageMcpAgentsHint", "count", 2)) })
	h.click("playwright")
	h.click("github")
	h.click("filesystem")
	h.click(h.tr("bulkManageMcpAgents"))
	h.has(h.tr("bulkManageMcpAgentsHint", "count", 1))
	h.tag("Codex") // dead while the dialog is busy
	close(release)
	h.pass(2 * time.Second)
	if h.HasText(h.tr("bulkAgentsConfirmRemoveTitle")) {
		t.Errorf("the closed dialog's question shows over the next one: %q", h.Texts())
	}
	h.click(h.tr("bulkAgentsApply"))
	h.until("the next one to write", func() bool { return len(b.sent()) > 0 })
	h.pass(500 * time.Millisecond)
	for _, call := range b.sent() {
		if !strings.Contains(call, `"name":"playwright"`) || !strings.Contains(call, `"removed":null`) {
			t.Errorf("it sent %q", call)
		}
	}
}

func TestClosedManageWritesNothing(t *testing.T) {
	release := make(chan struct{})
	b := &backend{}
	held(b, release)
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click("github")
	h.click(h.tr("manageAgents"))
	h.tag("Codex")
	h.click(h.tr("applyChanges"))
	h.button(h.tr("menu.close"))
	h.until("the dialog to close", func() bool { return !h.HasText(h.tr("applyChanges")) && !h.HasText(h.tr("applying")) })
	wantSent(t, b.sent())
	h.click(h.tr("manageAgents"))
	h.has(h.tr("applyChanges"))
	h.lacks(h.tr("applying"))
	close(release)
	h.pass(2 * time.Second)
	if got := b.sent(); len(got) != 0 {
		t.Errorf("a closed dialog sent %q", got)
	}
}

// The server leaves a config it cannot read out of both lists, with a 200.
func TestAnUnreadConfigIsNotNothingLost(t *testing.T) {
	b := &backend{}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click("github")
	h.click(h.tr("manageAgents"))
	b.mu.Lock()
	b.read = func(r *http.Request) (int, string, bool) {
		switch path := r.URL.Path; {
		case strings.HasSuffix(path, "/mcps/native"):
			return 200, "[]", true
		case strings.HasSuffix(path, "/mcps/unread"):
			return 200, `[{"agent":"codex","path":"/Users/demo/.codex/config.toml","error":"line 2"}]`, true
		case strings.HasSuffix(path, "/agents/all/mcps"):
			return 200, `[{"name":"github","enabled":true,"transport":{"type":"stdio","command":"npx"},"source":"global","agent":"claude"}]`, true
		}
		return 0, "", false
	}
	b.mu.Unlock()
	h.tag("Codex")
	h.click(h.tr("applyChanges"))
	h.shows("/Users/demo/.codex/config.toml: line 2")
	h.pass(time.Second)
	if got := b.sent(); len(got) != 0 {
		t.Errorf("with Codex's config unread it sent %q", got)
	}
}

// The first of two names that run the same has another key once it is alone.
func TestBulkDeleteRetriesTheSecondOfTwoNames(t *testing.T) {
	one := func(name string) string {
		return `{"name":"` + name + `","enabled":true,"transport":{"type":"stdio","command":"node","args":["a"]},"source":"global","agent":"claude"}`
	}
	list := "[" + one("work") + "," + one("home") + "]"
	b := &backend{}
	b.read = func(r *http.Request) (int, string, bool) {
		b.mu.Lock()
		defer b.mu.Unlock()
		return 200, list, strings.HasSuffix(r.URL.Path, "/agents/all/mcps")
	}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("multiSelect"))
	h.click("work")
	h.click("home")
	b.script(func(call string) (int, string) {
		if strings.Contains(call, "/mcps/home") {
			return 403, `{"error":"read only"}`
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		list = "[" + one("home") + "]"
		return 200, "{}"
	})
	h.click(h.tr("deleteSelected"))
	h.button(h.tr("deleteSelected"))
	h.shows(h.tr("bulkDeleteFailedItems", "count", 1, "items", "home (claude): read only"))
	h.pass(time.Second)
	h.has(h.tr("bulkDeleteMcpConfirm", "count", 1))
	b.script(nil)
	h.button(h.tr("deleteSelected"))
	h.pass(time.Second)
	wantSent(t, b.sent(), "DELETE agents/claude/mcps/home?confirm=true&scope=global")
}

func (h harness) bulkAddsCodex() {
	h.click(h.tr("multiSelect"))
	h.click("github")
	h.click("filesystem")
	h.click(h.tr("bulkManageMcpAgents"))
	h.tag("Codex")
	h.click(h.tr("bulkAgentsApply"))
}

func TestARemoteRefusalIsWorded(t *testing.T) {
	refuse := func(string) (int, string) {
		return 409, `{"error":"pass --agents claude,codex","code":"SHARED_FILE"}`
	}
	h := open(t, "/mcp", &backend{}, stub.Options{}, nil)
	remote := &backend{write: refuse}
	h.moveTo(remote)
	h.Settle(t)
	h.bulkAddsCodex()
	h.shows(h.tr("bulkAgentsSomeFailed", "success", 0, "failed", 1))
	h.has(h.tr("sharedFile"))
}

// So must an import of several servers, or the rest lands on another host.
func TestImportStaysOnItsHost(t *testing.T) {
	release := make(chan struct{})
	first, second := &backend{}, &backend{}
	first.write = func(string) (int, string) { <-release; return 200, "{}" }
	h := open(t, "/mcp", first, stub.Options{}, nil)
	h.click(h.tr("addMcpServer"))
	h.click(h.tr("importFromJson"))
	h.into(h.tr("jsonConfig"), `{"mcpServers":{"zeta":{"command":"z"},"alpha":{"command":"a"}}}`)
	h.click(h.tr("parseAndImport"))
	h.click(h.tr("confirm"))
	h.until("the first write", func() bool { return len(first.sent()) > 0 })
	h.button(h.tr("menu.close"))
	h.moveTo(second)
	close(release)
	h.pass(2 * time.Second)
	if got := second.sent(); len(got) != 0 {
		t.Errorf("the other host was sent %q", got)
	}
	if got := first.sent(); len(got) != 2 {
		t.Errorf("the first host was sent %q", got)
	}
}

// Once one copy is gone, another name comes first and takes the checked key.
func TestBulkDeleteRetriesTheCopyThatStayed(t *testing.T) {
	one := func(name, agent string) string {
		return `{"name":"` + name + `","enabled":true,"transport":{"type":"stdio","command":"node","args":["a"]},"source":"global","agent":"` + agent + `"}`
	}
	list := "[" + one("work", "claude") + "," + one("home", "codex") + "," + one("work", "gemini") + "]"
	b := &backend{}
	b.read = func(r *http.Request) (int, string, bool) {
		b.mu.Lock()
		defer b.mu.Unlock()
		return 200, list, strings.HasSuffix(r.URL.Path, "/agents/all/mcps")
	}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("multiSelect"))
	h.click("work")
	b.script(func(call string) (int, string) {
		if strings.Contains(call, "agents/gemini/") {
			return 403, `{"error":"read only"}`
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		// What came meanwhile was not confirmed.
		list = "[" + one("home", "codex") + "," + one("work", "gemini") + "," + one("work", "opencode") + "]"
		return 200, "{}"
	})
	h.click(h.tr("deleteSelected"))
	h.button(h.tr("deleteSelected"))
	h.shows(h.tr("bulkDeleteFailedItems", "count", 1, "items", "work (gemini): read only"))
	h.pass(time.Second)
	h.has(h.tr("bulkDeleteMcpConfirm", "count", 1) + "\nwork")
	b.script(nil)
	h.button(h.tr("deleteSelected"))
	h.pass(time.Second)
	wantSent(t, b.sent(), "DELETE agents/gemini/mcps/work?confirm=true&scope=global")
}

// Env and header values stay hidden across text and accessibility until
// revealed row by row, survive a refresh of the same server, hide again after
// switching servers, and copy as JSON keeps the real values.
func TestMaskedValuesInDetail(t *testing.T) {
	b := &backend{}
	envJSON := gitEnv
	b.read = func(r *http.Request) (int, string, bool) {
		if !strings.HasSuffix(r.URL.Path, "/agents/all/mcps") {
			return 0, "", false
		}
		b.mu.Lock()
		env := envJSON
		b.mu.Unlock()
		return 200, `[` +
			`{"name":"github","enabled":true,"transport":{"type":"stdio","command":"npx","args":["-y","@modelcontextprotocol/server-github"],"env":` + env + `},"source":"global","agent":"claude"},` +
			`{"name":"remote","enabled":true,"transport":{"type":"http","url":"https://api.example.com/mcp","headers":{"Authorization":"Bearer secret-hdr","X-Client":"aghub"}},"source":"global","agent":"claude"}` +
			`]`, true
	}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	noLeak := func(secret string) {
		t.Helper()
		if h.HasText(secret) {
			t.Fatalf("hidden value %q leaked into Texts: %q", secret, h.Texts())
		}
		for _, a := range h.AccessAll() {
			if strings.Contains(a.Name, secret) || strings.Contains(a.Description, secret) || strings.Contains(a.Value, secret) {
				t.Fatalf("hidden value %q leaked into AccessInfo: %+v", secret, a)
			}
		}
	}

	// Both visible env values are hidden on arrival.
	h.has("GITHUB_HOST", "GITHUB_PERSONAL_ACCESS_TOKEN", "••••••••")
	noLeak("github.example.com")
	noLeak("example-token-not-real")

	// Copy as JSON still copies the real unmasked values while hidden.
	h.click(h.tr("copyConfig"))
	h.shows(h.tr("copyConfigSuccess"))
	if clip := h.Clipboard(); !strings.Contains(clip, `"example-token-not-real"`) || !strings.Contains(clip, `"github.example.com"`) {
		t.Fatalf("copyConfig did not copy real values: %q", clip)
	}

	// Button is focusable by keyboard and reveals only its own row while keeping focus.
	showToken := h.tr("showValue", "name", "GITHUB_PERSONAL_ACCESS_TOKEN")
	hideToken := h.tr("hideValue", "name", "GITHUB_PERSONAL_ACCESS_TOKEN")
	if btn, ok := h.AccessByRole(ui.RoleButton, showToken); !ok || !btn.Focusable {
		t.Fatalf("reveal button missing or not focusable: %+v", btn)
	}
	if err := h.Focus(showToken); err != nil {
		t.Fatal(err)
	}
	h.Key(0, ui.KeySpace)
	h.pass(100 * time.Millisecond)
	h.has("example-token-not-real", hideToken)
	if !h.Focused(hideToken) {
		t.Error("reveal button lost focus after keyboard toggle")
	}
	noLeak("github.example.com")

	// A background refresh of the same server keeps the revealed row open and
	// leaves new or untouched rows hidden.
	b.mu.Lock()
	envJSON = `{"AAA_NEW":"brand-new-secret","GITHUB_HOST":"github.example.com","GITHUB_PERSONAL_ACCESS_TOKEN":"example-token-not-real","LOG_LEVEL":"info"}`
	b.mu.Unlock()
	h.click(h.tr("refreshServers"))
	h.shows("AAA_NEW")
	h.click(h.tr("showMore", "count", 2))
	h.has("example-token-not-real")
	noLeak("brand-new-secret")
	noLeak("github.example.com")

	// Switching to another server masks its headers too, and returning hides github again.
	h.click("remote")
	h.has("Authorization", "X-Client", "••••••••")
	noLeak("Bearer secret-hdr")
	noLeak("aghub")
	h.click(h.tr("showValue", "name", "Authorization"))
	h.has("Bearer secret-hdr")
	noLeak("aghub")

	h.click("github")
	h.click(h.tr("showMore", "count", 2))
	h.has("GITHUB_PERSONAL_ACCESS_TOKEN", showToken)
	noLeak("example-token-not-real")
}

// What is shown of one server stays hidden in another of the same name.
func TestSameNameIsMaskedApart(t *testing.T) {
	b := &backend{}
	b.read = func(r *http.Request) (int, string, bool) {
		if !strings.HasSuffix(r.URL.Path, "/agents/all/mcps") {
			return 0, "", false
		}
		server := func(command, token string) string {
			return `{"name":"github","enabled":true,"transport":{"type":"stdio","command":"` + command + `","args":[],"env":{"TOKEN":"` + token + `"}},"source":"global","agent":"claude"}`
		}
		return 200, "[" + server("one", "first-token") + "," + server("two", "second-token") + "]", true
	}
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("showValue", "name", "TOKEN"))
	h.has("first-token")
	h.click("two") // the line under its name in the list
	h.has(h.tr("showValue", "name", "TOKEN"))
	h.lacks("second-token", "first-token")
}

// A star pops as it is set, and does nothing as it is taken away.
func TestStarPopsAsItIsSet(t *testing.T) {
	h := open(t, "/mcp", &backend{}, stub.Options{}, nil)
	h.click("filesystem")
	for _, c := range []struct {
		label string
		pops  bool
	}{{"starServer", true}, {"unstarServer", false}} {
		if err := h.Click(h.tr(c.label)); err != nil {
			t.Fatal(err)
		}
		h.Advance(140 * time.Millisecond) // past the button's own way back
		if h.Animating() != c.pops {
			t.Errorf("%s moves %v", c.label, h.Animating())
		}
		h.Advance(time.Second)
	}
}

// servers answers the list with what list returns, which a test changes under
// the lock.
func servers(list func() string) *backend {
	b := &backend{}
	b.read = func(r *http.Request) (int, string, bool) {
		if !strings.HasSuffix(r.URL.Path, "/agents/all/mcps") {
			return 0, "", false
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		return 200, list(), true
	}
	return b
}

func server(name, agent, command, token string) string {
	return `{"name":"` + name + `","enabled":true,"transport":{"type":"stdio","command":"` + command + `","args":[],"env":{"TOKEN":"` + token + `"}},"source":"global","agent":"` + agent + `"}`
}

// Without a choice the detail is of the first server: another agent's taking
// that place is another server, though of the same name.
func TestSameNameInTheFirstPlaceIsMasked(t *testing.T) {
	first := server("github", "claude", "one", "first-token") + ","
	b := servers(func() string { return "[" + first + server("github", "codex", "two", "second-token") + "]" })
	h := open(t, "/mcp", b, stub.Options{}, nil)
	h.click(h.tr("showValue", "name", "TOKEN"))
	h.has("first-token")
	b.mu.Lock()
	first = ""
	b.mu.Unlock()
	h.click(h.tr("refreshServers"))
	h.until("the second server", func() bool { return !h.HasText("one") })
	h.has("TOKEN")
	h.lacks("second-token")
}

// The dialog names the server it writes to, as it is when it opens.
func TestManageNamesWhatItWrites(t *testing.T) {
	name := "before-name"
	b := servers(func() string { return "[" + server(name, "claude", "one", "x") + "]" })
	h := open(t, "/mcp", b, stub.Options{}, nil)
	b.mu.Lock()
	name = "renamed"
	b.mu.Unlock()
	h.click(h.tr("refreshServers"))
	h.shows("renamed")
	h.click(h.tr("manageAgents"))
	h.has(h.tr("manageAgentsOf", "name", "renamed"))
	h.tag("Codex")
	h.click(h.tr("applyChanges"))
	h.until("a request", func() bool { return len(b.sent()) > 0 })
	if got := b.sent()[0]; !strings.Contains(got, `"name":"renamed"`) {
		t.Errorf("sent %q", got)
	}
}

// A form opened before the first answer would be lost when that is a failure.
func TestNoFormBeforeTheFirstAnswer(t *testing.T) {
	h := open(t, "/mcp", nil, stub.Options{Delay: time.Second}, nil)
	add := func() bool {
		a, ok := h.AccessNamed(h.tr("addMcpServer"))
		if !ok {
			t.Fatalf("no button: %q", h.Texts())
		}
		return !a.Disabled
	}
	if add() {
		t.Error("a server can be added while the list loads")
	}
	h.Settle(t)
	if !add() {
		t.Error("no server can be added after it")
	}
}

// Two buttons say "manage agents" in the mode, and a screen reader tells them apart.
func TestBulkManageHasANameOfItsOwn(t *testing.T) {
	h := open(t, "/mcp", nil, stub.Options{}, nil)
	h.click(h.tr("multiSelect"))
	h.click("github")
	n := 0
	for _, a := range h.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == h.tr("manageAgents") {
			n++
		}
	}
	if _, ok := h.AccessByRole(ui.RoleButton, h.tr("bulkManageMcpAgents")); n != 1 || !ok {
		t.Errorf("%d buttons are called %q, the one of the bar by its own name: %v", n, h.tr("manageAgents"), ok)
	}
}

func TestBarLeavesTheLastServer(t *testing.T) {
	h := open(t, "/mcp", nil, stub.Options{}, nil)
	h.click(h.tr("multiSelect"))
	h.click("github")
	pagetest.ChecksLastRow(t, h.Tester, 160, "內部知識庫搜尋伺服器", true)
}

// What was shown is that value: another in its place, of whichever agent, is
// hidden.
func TestNewValueIsMasked(t *testing.T) {
	remote := func(host, token string) string {
		return `{"name":"github","enabled":true,"transport":{"type":"streamable_http","url":"https://` + host + `/mcp","headers":{"TOKEN":"` + token + `"}},"source":"global","agent":"claude"}`
	}
	codex := server("github", "codex", "one", "old-token")
	for _, c := range []struct {
		name string
		// lists follow each other; the value is shown in the one before the last.
		lists []string
		by    string
	}{
		{"the server splits again", []string{server("github", "claude", "one", "old-token") + "," + codex, codex, server("github", "claude", "two", "new-token") + "," + codex}, "two"},
		{"new address and header", []string{remote("one.example", "old-token"), remote("two.example", "new-token")}, "https://two.example/mcp"},
	} {
		t.Run(c.name, func(t *testing.T) {
			at := 0
			b := servers(func() string { return "[" + c.lists[at] + "]" })
			h := open(t, "/mcp", b, stub.Options{}, nil)
			next := func() {
				b.mu.Lock()
				at++
				b.mu.Unlock()
				h.click(h.tr("refreshServers"))
				h.Settle(t)
			}
			for range len(c.lists) - 2 {
				next()
			}
			h.click(h.tr("showValue", "name", "TOKEN"))
			h.has("old-token")
			h.click(h.tr("refreshServers"))
			h.Settle(t)
			h.has("old-token")
			next()
			h.until("the new server", func() bool { return h.HasText(c.by) })
			h.lacks("new-token")
		})
	}
}

// Once hidden, an earlier value that comes back is hidden too.
func TestEarlierValueIsMasked(t *testing.T) {
	command, token := "one", "old-token"
	b := servers(func() string { return "[" + server("github", "claude", command, token) + "]" })
	h := open(t, "/mcp", b, stub.Options{}, nil)
	change := func(c, v string) {
		b.mu.Lock()
		command, token = c, v
		b.mu.Unlock()
		h.click(h.tr("refreshServers"))
		h.until("the change", func() bool { return h.HasText(c) })
	}
	h.click(h.tr("showValue", "name", "TOKEN"))
	h.has("old-token")
	change("two", "new-token")
	h.click(h.tr("showValue", "name", "TOKEN"))
	h.has("new-token")
	h.click(h.tr("hideValue", "name", "TOKEN"))
	change("three", "old-token")
	h.lacks("old-token")
}
