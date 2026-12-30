package plugins

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/api/query"
	"github.com/audichuang/agentbutler/go-desktop/internal/i18n"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/pagetest"
	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

const (
	design = "frontend-design@claude-plugins-official"
	docs   = "context7@claude-plugins-official"
)

// backend is what the stub forwards to: the recordings, with every write kept,
// routes that can be made to fail, and the detail of the plugin asked for.
type backend struct {
	inner http.Handler

	mu   sync.Mutex
	sent []string
	// fails answers a request whose "METHOD path" or body holds the key.
	fails map[string]string
	// code is that of the failures, "" for PLUGIN_FAILED.
	code string
	// gone answers 404 below that path.
	gone string
	// answers takes the place of the recording for a path.
	answers map[string]string
	// hold, while open, keeps every write unanswered, or only those whose path
	// holds holdPath when set.
	hold     chan struct{}
	holdPath string
	// holdReads keeps the reads of that path unanswered.
	holdReads string
}

func (b *backend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	body, _ := io.ReadAll(r.Body)
	line := r.Method + " " + path
	if r.URL.RawQuery != "" {
		query, _ := url.QueryUnescape(r.URL.RawQuery)
		line += "?" + query
	}
	if len(body) > 0 {
		line += " " + string(body)
	}
	b.mu.Lock()
	b.sent = append(b.sent, line)
	failure, hold, holdPath := "", b.hold, b.holdPath
	for match, reason := range b.fails {
		if strings.Contains(line, match) {
			failure = reason
		}
	}
	answer, code := b.answers[path], b.code
	gone := b.gone != "" && strings.HasPrefix(path, b.gone)
	held := b.holdReads != "" && b.holdReads == path
	b.mu.Unlock()
	if gone {
		http.NotFound(w, r)
		return
	}
	if held {
		<-r.Context().Done()
		return
	}
	if r.Method != http.MethodGet && hold != nil && (holdPath == "" || strings.Contains(path, holdPath)) {
		select {
		case <-hold:
		case <-r.Context().Done():
			return
		}
	}
	if failure != "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": failure, "code": cmp.Or(code, "PLUGIN_FAILED")})
		return
	}
	if answer != "" {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, answer)
		return
	}
	b.inner.ServeHTTP(w, r)
}

// writes are the requests that change something.
func (b *backend) writes() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(b.sent), func(s string) bool { return strings.HasPrefix(s, "GET ") })
}

func (b *backend) count(prefix string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, s := range b.sent {
		if s == prefix || strings.HasPrefix(s, prefix+"?") {
			n++
		}
	}
	return n
}

func (b *backend) set(change func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change()
}

type fixture struct {
	pagetest.Page
	*backend
	t *testing.T
	// options are the stub's without what fails it.
	options stub.Options
}

func open(t *testing.T, o stub.Options) fixture {
	t.Helper()
	b := &backend{inner: stub.PluginDetails(stub.New(stub.Options{Page: "plugins", Empty: o.Empty})), fails: map[string]string{}, answers: map[string]string{}}
	server := httptest.NewServer(b)
	t.Cleanup(func() {
		server.CloseClientConnections()
		server.Close()
	})
	o.Upstream, _ = url.Parse(server.URL)
	healthy := stub.Options{Page: "plugins", Upstream: o.Upstream}
	return fixture{pagetest.Open(t, "/cc-plugins", View, o, nil), b, t, healthy}
}

func (f fixture) tr(key string, args ...any) string { return f.Env.T.T(key, args...) }

func (f fixture) click(name string) {
	f.t.Helper()
	if err := f.Click(name); err != nil {
		f.t.Fatal(err)
	}
	f.Advance(50 * time.Millisecond)
}

// until waits for what a write, which Settle does not see, leads to.
func (f fixture) until(what string, ok func() bool) {
	f.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		f.Advance(50 * time.Millisecond)
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.t.Fatalf("no %s; sent %q, shown %q", what, f.writes(), f.Texts())
}

func (f fixture) says(text string) bool {
	return slices.ContainsFunc(f.Texts(), func(s string) bool { return strings.Contains(s, text) })
}

func (f fixture) see(text string) {
	f.t.Helper()
	f.until("text "+text, func() bool { return f.says(text) })
}

// sends waits for the writes to be exactly want.
func (f fixture) sends(want ...string) {
	f.t.Helper()
	f.until("requests "+strings.Join(want, " | "), func() bool { return len(f.writes()) >= len(want) })
	if got := f.writes(); !slices.Equal(got, want) {
		f.t.Fatalf("sent %q, want %q", got, want)
	}
}

func TestShowsAndSelects(t *testing.T) {
	f := open(t, stub.Options{})
	for _, text := range []string{"frontend-design", "superpowers", "context7", "figma-bridge", "design-review-繁體中文檢查清單", "v1.2.0"} {
		if !f.says(text) {
			t.Fatalf("%q is not shown in %q", text, f.Texts())
		}
	}
	f.click("context7")
	f.until("its detail", func() bool {
		return f.count("GET plugins/detail?plugin_id="+docs) > 0 || f.count("GET plugins/detail") > 1
	})
	f.Settle(t)
	if f.says("figma-bridge") {
		t.Fatalf("the detail did not follow the selection: %q", f.Texts())
	}
}

func TestSearch(t *testing.T) {
	f := open(t, stub.Options{})
	f.click(f.tr("searchPlugins"))
	f.Type("superp")
	f.Advance(100 * time.Millisecond)
	if _, ok := f.AccessNamed("context7"); ok {
		t.Fatalf("context7 still listed: %q", f.Texts())
	}
	f.Type("zzzzz")
	f.see(f.tr("noPluginsMatch"))
	// React's field has this button too, but cuts it off.
	// Its name is the kit's, in English.
	f.click("Clear search")
	f.see("context7")
}

func TestRefresh(t *testing.T) {
	f := open(t, stub.Options{})
	skills := query.Observe(f.Env.Queries, query.SkillList(f.Env.API, "global", ""))
	defer skills.Close()
	f.until("the skills", func() bool { return skills.State().HasData })
	lists, skillLists := f.count("GET plugins"), f.count("GET agents/all/skills")
	f.click(f.tr("refreshPlugins"))
	f.until("both read again", func() bool {
		return f.count("GET plugins") == lists+1 && f.count("GET agents/all/skills") == skillLists+1
	})
	f.Settle(t)
	f.see("figma-bridge")

	// A refresh that fails says why and keeps what was read.
	f.set(func() { f.fails["GET plugins"] = "claude is gone" })
	f.click(f.tr("refreshPlugins"))
	f.see("claude is gone")
	f.see("superpowers")
}

func TestGroupsFold(t *testing.T) {
	f := open(t, stub.Options{})
	group := "obra/superpowers-marketplace"
	listed := func() bool { _, ok := f.AccessNamed("superpowers"); return ok }
	if !listed() {
		t.Fatalf("shown %q", f.Texts())
	}
	f.click(group)
	f.until("it folded", func() bool { return !listed() })
	// A search opens it, and leaves it folded after.
	f.click(f.tr("searchPlugins"))
	f.Type("superp")
	f.until("the match", listed)
	for range "superp" {
		f.Key(0, ui.KeyBackspace)
	}
	f.until("it folded again", func() bool { return !listed() })
	f.click(group)
	f.until("it open", listed)
}

func TestLoadingIsNotEmpty(t *testing.T) {
	f := open(t, stub.Options{Delay: time.Hour})
	if f.says(f.tr("noPluginsInstalled")) || f.says("frontend-design") {
		t.Fatalf("loading shows %q", f.Texts())
	}
}

func TestMarketLoadingIsNotEmpty(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.holdReads = "plugins-market" })
	f.click(f.tr("installFromMarket"))
	f.until("the request", func() bool { return f.count("GET plugins-market") == 1 })
	f.Advance(time.Second)
	if f.says(f.tr("noPluginsFound")) || f.says(f.tr("availablePluginsCount", "count", 0)) {
		t.Fatalf("loading says there is none: %q", f.Texts())
	}
}

func TestLongNameStaysInTheDetail(t *testing.T) {
	const long = "繁體中文超長名稱外掛-用來確認清單與標題在很窄的欄位裡會正確截斷而不是撐破版面"
	f := open(t, stub.Options{})
	f.click(long)
	f.until("its detail", func() bool { return f.count("GET plugins/detail?plugin_id="+long+"@本機社群市集") == 1 })
	f.Settle(t)
	titles := 0
	for _, el := range f.AccessAll() {
		// The page alone: the list column is the first 320.
		if el.Name == long && el.UnclippedBounds.X > 320 {
			titles++
			if right := el.UnclippedBounds.X + el.UnclippedBounds.W; right > 1200 {
				t.Fatalf("the title ends at %v", right)
			}
		}
	}
	if titles != 1 {
		t.Fatalf("%d titles in %q", titles, f.Texts())
	}
	// The actions are still there beside it.
	f.click(f.tr("uninstallPlugin"))
	f.see(f.tr("confirmUninstallInScope", "name", long, "scope", f.tr("scopeSwitchGlobal")))
}

func TestEmpty(t *testing.T) {
	f := open(t, stub.Options{Empty: true})
	f.see(f.tr("noPluginsInstalled"))
	f.see(f.tr("pluginsEmptyStateHint"))
	f.click(f.tr("browseMarketplace"))
	f.see(f.tr("noPluginsFound"))
}

func TestListFailsAndRetries(t *testing.T) {
	f := open(t, stub.Options{Fail: true})
	f.see(f.tr("errorBoundaryTitle"))
	if f.says(f.tr("noPluginsInstalled")) {
		t.Fatalf("a failure reads as empty: %q", f.Texts())
	}
	f.Stub.Set(f.options)
	f.click(f.tr("retry"))
	f.see("figma-bridge")
}

// Without the claude CLI the list fails, and the page says that it is missing.
func TestListFailureNamesTheMissingCLI(t *testing.T) {
	f := open(t, stub.Options{Fail: true})
	f.see(f.tr("errorBoundaryDescription"))
	f.set(func() {
		f.answers["plugins"] = "not a list"
		f.answers["plugins/cli/status"] = `{"installed":false,"error":"claude CLI not found in PATH"}`
	})
	f.Stub.Set(f.options)
	f.click(f.tr("retry"))
	f.see("claude CLI not found in PATH")
}

func TestAnEarlierTimerDoesNotTurnTheClockBack(t *testing.T) {
	var m market
	late := time.Now().Add(time.Hour)
	m.fired(late)
	m.fired(late.Add(-time.Minute))
	if got := m.now(); !got.Equal(late) {
		t.Errorf("the clock reads %v after %v", got, late)
	}
}

func TestDetailBeingReadSpins(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.holdReads = "plugins/detail" })
	f.click("context7")
	f.until("the request", func() bool { return f.count("GET plugins/detail?plugin_id="+docs) == 1 })
	f.Advance(time.Second)
	if _, ok := f.AccessNamed("Loading"); !ok {
		t.Fatalf("a detail being read shows as one with nothing in it: %q", f.Texts())
	}
}

func TestDetailFailureSaysWhy(t *testing.T) {
	f := open(t, stub.Options{Broken: "plugins/detail"})
	f.see("status code 500")
	// What the list answered still shows.
	if !f.says("frontend-design") {
		t.Fatalf("shown %q", f.Texts())
	}
	f.Stub.Set(f.options)
	f.click(f.tr("retry"))
	f.see("figma-bridge")
}

func TestEnableAndDisable(t *testing.T) {
	f := open(t, stub.Options{})
	f.click(f.tr("disablePlugin"))
	f.sends("POST plugins/disable?plugin_id=" + design)
}

func TestToggleFailureSaysWhy(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.fails["plugins/disable"] = "Failed to disable plugin" })
	f.click(f.tr("disablePlugin"))
	f.see("Failed to disable plugin")
	// The switch is back on.
	f.until("the switch back", func() bool { _, ok := f.AccessNamed(f.tr("disablePlugin")); return ok })
}

func TestUpdate(t *testing.T) {
	f := open(t, stub.Options{})
	read := f.count("GET plugins")
	f.click(f.tr("updatePlugin"))
	f.sends(`POST plugins/update {"plugin_id":"` + design + `","scope":"global"}`)
	f.see(f.tr("pluginUpdated", "version", "1.3.0"))
	f.see(f.tr("pluginUpdateRestartHint"))
	f.until("a reread", func() bool { return f.count("GET plugins") > read })
}

// Nothing newer is a success of its own, not "updated to" the version it had.
func TestUpdateWithNothingNewer(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() {
		f.answers["plugins/update"] = `{"success":true,"message":"Plugin is already up to date","restart_required":false}`
	})
	f.click(f.tr("updatePlugin"))
	f.sends(`POST plugins/update {"plugin_id":"` + design + `","scope":"global"}`)
	f.see(f.tr("sourceStateCurrent"))
	if f.says(f.tr("pluginUpdated", "version", "1.2.0")) || f.says(f.tr("pluginUpdateRestartHint")) {
		t.Fatalf("shown %q", f.Texts())
	}
}

// A failed write shows the reason alone, as the React app does.
func TestFailedWritesSayWhy(t *testing.T) {
	for _, c := range []struct {
		name, path string
		act        func(f fixture)
	}{
		{"update", "plugins/update", func(f fixture) { f.click(f.tr("updatePlugin")) }},
		{"uninstall", "plugins/uninstall", func(f fixture) { f.click(f.tr("uninstallPlugin")); f.click(f.tr("uninstall")) }},
		{"reinstall", "plugins/uninstall", func(f fixture) { f.click(f.tr("reinstallPlugin")); f.click(f.tr("reinstall")) }},
		{"install", "plugins/install", func(f fixture) { f.market(); f.click(f.tr("install") + " code-review") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := open(t, stub.Options{})
			f.set(func() { f.fails[c.path] = "disk is full" })
			c.act(f)
			f.see("disk is full")
			f.Advance(time.Second)
			for _, text := range f.Texts() {
				if text == "code-review@claude-plugins-official" {
					t.Fatalf("shown %q", f.Texts())
				}
			}
			if n := len(f.writes()); n != 1 {
				t.Fatalf("sent %q", f.writes())
			}
		})
	}
}

// It may have been removed before the failure, by a request that timed out say.
func TestFailedUninstallReadsAgain(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.fails["plugins/uninstall"] = "disk is full" })
	read := f.count("GET plugins")
	f.click(f.tr("uninstallPlugin"))
	f.click(f.tr("uninstall"))
	f.see("disk is full")
	f.until("a reread", func() bool { return f.count("GET plugins") > read })
}

func TestScopeChoosesWhereTheyGo(t *testing.T) {
	f := open(t, stub.Options{})
	f.click(f.tr("scope"))
	f.click(f.tr("scopeSwitchProject"))
	f.click(f.tr("updatePlugin"))
	f.sends(`POST plugins/update {"plugin_id":"` + design + `","scope":"project"}`)
}

func TestPendingUpdateIsSentOnce(t *testing.T) {
	f := open(t, stub.Options{})
	hold := make(chan struct{})
	f.set(func() { f.hold = hold })
	f.click(f.tr("updatePlugin"))
	f.until("the request", func() bool { return len(f.writes()) == 1 })
	f.Click(f.tr("updatePlugin"))
	f.Advance(200 * time.Millisecond)
	if n := len(f.writes()); n != 1 {
		t.Fatalf("sent %d times", n)
	}
	close(hold)
	f.see(f.tr("pluginUpdated", "version", "1.3.0"))
}

// A write refused before the window drew what it hoped for changes nothing that
// the window sees.
func TestToggleRefusedAtOnceLeavesTheSwitch(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.fails["plugins/disable"] = "Failed to disable plugin" })
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1)) // the click is drawn before anything is sent
	if err := f.Click(f.tr("disablePlugin")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	f.see("Failed to disable plugin")
	f.Advance(time.Second)
	if _, ok := f.AccessByRole(ui.RoleSwitch, f.tr("disablePlugin")); !ok {
		t.Fatal("the switch is off, the plugin on")
	}
}

func TestUninstallAsksFirst(t *testing.T) {
	f := open(t, stub.Options{})
	f.click(f.tr("uninstallPlugin"))
	f.see(f.tr("confirmUninstallInScope", "name", "frontend-design", "scope", f.tr("scopeSwitchGlobal")))
	f.click(f.tr("cancel"))
	f.Advance(time.Second)
	if w := f.writes(); len(w) != 0 {
		t.Fatalf("cancel sent %q", w)
	}
	f.click(f.tr("uninstallPlugin"))
	f.click(f.tr("uninstall"))
	f.sends(`POST plugins/uninstall {"plugin_id":"` + design + `","scope":"global","keep_data":false,"prune":false}`)
	f.see(f.tr("pluginUninstalled"))
}

func TestReinstall(t *testing.T) {
	f := open(t, stub.Options{})
	f.click(f.tr("reinstallPlugin"))
	f.click(f.tr("reinstall"))
	f.sends(
		`POST plugins/uninstall {"plugin_id":"`+design+`","scope":"global","keep_data":true,"prune":false}`,
		`POST plugins/install {"plugin_id":"`+design+`","scope":"global"}`,
	)
	f.see(f.tr("pluginReinstalled"))
}

func TestReinstallThatStopsHalfway(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.fails["plugins/install"] = "Failed to install plugin" })
	read := f.count("GET plugins")
	f.click(f.tr("reinstallPlugin"))
	f.click(f.tr("reinstall"))
	f.see("Failed to install plugin")
	f.until("a reread", func() bool { return f.count("GET plugins") > read })
}

// twoPlugins checks frontend-design and context7 and asks to uninstall them.
func twoPlugins(f fixture) {
	f.t.Helper()
	f.click(f.tr("multiSelect"))
	f.click("frontend-design")
	f.click("context7")
	f.see("已選 2")
	f.click(f.tr("deleteSelected"))
	f.see(f.tr("bulkUninstallPluginsConfirm", "count", 2))
	f.see("frontend-design, context7")
}

func TestMultiSelectDone(t *testing.T) {
	f := open(t, stub.Options{})
	f.click(f.tr("multiSelect"))
	f.click("context7")
	// frontend-design is on show, but was not picked.
	f.see("已選 1")
	f.click(f.tr("doneSelecting"))
	f.until("the bar gone", func() bool { return !f.says("已選 1") })
	// Nothing stays checked for the next time.
	f.click(f.tr("multiSelect"))
	f.Advance(time.Second)
	if f.says("已選") {
		t.Fatalf("still checked: %q", f.Texts())
	}
	if w := f.writes(); len(w) != 0 {
		t.Fatalf("sent %q", w)
	}
}

func TestBulkUninstall(t *testing.T) {
	f := open(t, stub.Options{})
	twoPlugins(f)
	f.click(f.tr("deleteSelected"))
	f.until("three requests", func() bool { return len(f.writes()) == 3 })
	got := f.writes()
	slices.Sort(got)
	want := []string{
		`POST plugins/uninstall {"plugin_id":"` + docs + `","scope":"global","keep_data":false,"prune":false}`,
		`POST plugins/uninstall {"plugin_id":"` + design + `","scope":"global","keep_data":false,"prune":false}`,
		`POST plugins/uninstall {"plugin_id":"` + design + `","scope":"project","keep_data":false,"prune":false}`,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("sent %q", got)
	}
	f.see(f.tr("pluginsUninstalled", "count", 2))
}

func TestBulkUninstallThatPartlyFails(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.fails[`"`+docs] = "Failed to uninstall plugin" })
	twoPlugins(f)
	f.click(f.tr("deleteSelected"))
	f.see(docs + " (global): Failed to uninstall plugin")
	// The dialog stays for another try.
	f.see(f.tr("bulkDeleteConfirmTitle"))
}

func TestPluginLinks(t *testing.T) {
	f := open(t, stub.Options{})
	f.click(f.tr("openRepository"))
	if got := f.OpenedURLs(); !slices.Equal(got, []string{"https://github.com/anthropics/claude-plugins-official"}) {
		t.Fatalf("opened %q", got)
	}
	f.FailOpenURL(errors.New("no browser"))
	f.click(f.tr("openRepository"))
	f.see("no browser")

	f.click(f.tr("openFolder"))
	f.sends("POST plugins/open-folder?plugin_id=" + design + "&scope=global")
	f.click(f.tr("editInEditor") + " frontend-design")
	f.until("the editor request", func() bool { return len(f.writes()) == 2 })
	want := `POST plugins/open-skill-in-editor {"plugin_id":"` + design + `","scope":"global","skill_name":"frontend-design","editor":"vs_code"}`
	if got := f.writes()[1]; got != want {
		t.Fatalf("sent %q", got)
	}
}

// Without the editors there is nothing to edit with, and React only hides the
// button.
func TestEditorsThatCannotBeReadSayWhy(t *testing.T) {
	f := open(t, stub.Options{Broken: "integrations/code-editors"})
	f.see("status code 500")
	if _, ok := f.AccessNamed(f.tr("editInEditor") + " frontend-design"); ok {
		t.Error("an edit button with no editor")
	}
}

func TestCopyServer(t *testing.T) {
	f := open(t, stub.Options{})
	f.Resize(1200, 2400) // the server cards are below the fold
	f.click(f.tr("copy") + " figma-bridge")
	if got := f.Clipboard(); !strings.HasPrefix(got, "npx -y @figma/mcp-server") {
		t.Fatalf("copied %q", got)
	}
	f.see(f.tr("copied"))
	f.click(f.tr("copyConfig") + " figma-bridge")
	var config map[string]map[string]any
	if err := json.Unmarshal([]byte(f.Clipboard()), &config); err != nil || config["mcpServers"]["figma-bridge"] == nil {
		t.Fatalf("copied %q: %v", f.Clipboard(), err)
	}
	f.FailClipboard(errors.New("denied"))
	f.click(f.tr("copyConfig") + " design-tokens")
	f.see("denied")
}

func TestShowMoreVariables(t *testing.T) {
	f := open(t, stub.Options{})
	f.Resize(1200, 2400)
	if f.says("NODE_ENV") {
		t.Fatalf("all variables shown: %q", f.Texts())
	}
	f.click(f.tr("showMore", "count", 1))
	f.see("NODE_ENV")
	f.click(f.tr("showLess"))
	f.until("them folded", func() bool { return !f.says("NODE_ENV") })
}

func installLine(id string) string {
	return `POST plugins/install {"plugin_id":"` + id + `","scope":"global"}`
}

func (f fixture) market() {
	f.t.Helper()
	f.click(f.tr("installFromMarket"))
	f.Settle(f.t)
	f.see(f.tr("availablePluginsCount", "count", 8))
}

func TestMarketInstall(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()
	f.click(f.tr("install") + " code-review")
	f.sends(installLine("code-review@claude-plugins-official"))
	f.see(f.tr("pluginInstalled", "id", "code-review@claude-plugins-official"))
	f.see("4.5萬")
}

func TestMarketInstallIsPendingAndSentOnce(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()
	hold := make(chan struct{})
	f.set(func() { f.hold = hold })
	f.click(f.tr("install") + " code-review")
	f.until("the request", func() bool { return len(f.writes()) == 1 })
	f.Click(f.tr("install") + " code-review")
	f.click(f.tr("pluginInstallAllCount", "count", 3))
	f.until("the rest", func() bool { return len(f.writes()) == 2 })
	f.Advance(200 * time.Millisecond)
	// One install of each at a time, and none twice by the batch.
	if got := f.writes(); got[1] == got[0] {
		t.Fatalf("sent %q", got)
	}
	close(hold)
	f.until("all of them", func() bool { return len(f.writes()) == 4 })
}

func TestMarketScrollStays(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()
	at, _ := f.Find("security-guidance")
	f.Wheel(at.Center(), 0, 100, true, 0)
	f.Advance(time.Second)
	scrolled, _ := f.Find("security-guidance")
	f.Env.Changed() // any answer remakes the rows
	f.Advance(time.Second)
	if now, _ := f.Find("security-guidance"); now != scrolled || scrolled == at {
		t.Fatalf("from %v to %v, then %v", at, scrolled, now)
	}
}

func TestMarketInstallAllGoesOnPastAFailure(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.fails[`"security-guidance@`] = "Failed to install plugin" })
	f.market()
	f.click(f.tr("pluginInstallAllCount", "count", 4))
	// Every listed plugin is installed, one after another, in the list's order.
	f.sends(
		installLine("code-review@claude-plugins-official"),
		installLine("security-guidance@claude-plugins-official"),
		installLine("postgres-tools@claude-plugins-official"),
		installLine("episodic-memory@superpowers-marketplace"),
	)
	f.see("Failed to install plugin")
	// The one that failed is offered again.
	f.see(f.tr("pluginInstallAllCount", "count", 1))
}

// What the market holds may change while a button is held: it installs only what
// was listed as it was pressed.
func TestMarketInstallsOnlyWhatWasListed(t *testing.T) {
	entry := func(id string) string {
		return `{"id":"` + id + `","name":"` + id + `","description":"","category":"","installs":1}`
	}
	for _, selected := range []bool{false, true} {
		for _, c := range []struct {
			name  string
			then  string
			drawn bool
			want  []string
		}{
			{"more than listed", entry("one@market") + "," + entry("two@market"), false, []string{installLine("one@market")}},
			{"another one", entry("two@market"), true, nil},
		} {
			t.Run(fmt.Sprint(c.name, " selected ", selected), func(t *testing.T) {
				f := open(t, stub.Options{})
				f.set(func() { f.answers["plugins-market"] = "[" + entry("one@market") + "]" })
				f.click(f.tr("installFromMarket"))
				f.Settle(t)
				button := f.tr("pluginInstallAllCount", "count", 1)
				if selected {
					f.click(f.tr("select") + " one@market")
					button = f.tr("pluginInstallSelectedCount", "count", 1)
				}
				at, ok := f.AccessNamed(button)
				if !ok {
					t.Fatalf("no %s: %q", button, f.Texts())
				}
				f.Press(at.Bounds.Center(), 0)
				read := f.count("GET plugins-market")
				f.set(func() { f.answers["plugins-market"] = "[" + c.then + "]" })
				f.Env.Queries.PluginsWritten()
				for f.count("GET plugins-market") == read {
					time.Sleep(time.Millisecond)
				}
				time.Sleep(100 * time.Millisecond) // the answer is read, and not drawn yet
				if c.drawn {
					f.see("two@market")
				}
				f.Release(at.Bounds.Center())
				f.Advance(time.Second)
				time.Sleep(200 * time.Millisecond)
				f.Advance(time.Second)
				if got := f.writes(); !slices.Equal(got, c.want) {
					t.Errorf("sent %q, want %q", got, c.want)
				}
			})
		}
	}
}

func TestMarketInstallSelected(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()
	f.see(f.tr("pluginInstallSelectedCount", "count", 0))
	f.click(f.tr("select") + " security-guidance")
	f.see(f.tr("pluginInstallSelectedCount", "count", 1))
	// What is ticked survives a look at the marketplaces, and the install
	// buttons stay on the plugins tab only.
	f.click(f.tr("pluginMarketTabMarketplaces"))
	f.Settle(t)
	if f.says(f.tr("pluginInstallSelectedCount", "count", 1)) || f.says(f.tr("pluginInstallAllCount", "count", 4)) {
		t.Fatalf("install buttons showed on sources tab: %q", f.Texts())
	}
	f.click(f.tr("pluginMarketTabPlugins"))
	f.see(f.tr("pluginInstallSelectedCount", "count", 1))
	f.click(f.tr("pluginInstallSelectedCount", "count", 1))
	f.sends(installLine("security-guidance@claude-plugins-official"))
}

func TestMarketRows(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()
	f.click(f.tr("uninstallPlugin") + " context7")
	f.see(f.tr("confirmUninstallInScope", "name", "context7", "scope", f.tr("scopeSwitchGlobal")))
	// Escape answers neither the question nor the market under it.
	f.Key(0, ui.KeyEscape)
	f.Advance(time.Second)
	f.see(f.tr("confirmUninstallInScope", "name", "context7", "scope", f.tr("scopeSwitchGlobal")))
	f.see("episodic-memory")
	f.click(f.tr("uninstall"))
	f.sends(`POST plugins/uninstall {"plugin_id":"` + docs + `","scope":"global","keep_data":false,"prune":false}`)
	f.click(f.tr("updatePlugin") + " frontend-design")
	f.until("the update", func() bool { return len(f.writes()) == 2 })
	f.click(f.tr("enablePlugin") + " context7")
	f.until("the enable", func() bool { return len(f.writes()) == 3 })
	if got := f.writes()[2]; got != "POST plugins/enable?plugin_id="+docs {
		t.Fatalf("sent %q", got)
	}
}

func TestMarketFailsAndRetries(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.fails["GET plugins-market"] = "market is down" })
	f.click(f.tr("installFromMarket"))
	f.see("market is down")
	if f.says(f.tr("noPluginsFound")) || f.says(f.tr("availablePluginsCount", "count", 0)) {
		t.Fatalf("a failure reads as empty: %q", f.Texts())
	}
	f.set(func() { clear(f.fails) })
	f.click(f.tr("retry"))
	f.see("code-review")

	// A reading that fails later keeps the market.
	f.set(func() { f.fails["GET plugins-market"] = "market went away" })
	f.click(f.tr("install") + " code-review")
	f.see("market went away")
	f.see("code-review")
}

func TestMarketSearchAndCategory(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()
	f.click(f.tr("searchPlugins"))
	f.Type("SECURITY")
	f.see(f.tr("showingPluginsCount", "filtered", 1, "total", 8))
	if !f.says("security-guidance") || f.says("postgres-tools") {
		t.Fatalf("the search shows %q", f.Texts())
	}
	f.Type(" zzzzz")
	f.see(f.tr("noPluginsFound"))
	// Leaving forgets the search, so that the next look shows all.
	f.closeMarket(1)
	f.market()

	f.click(f.tr("pluginMarketCategory"))
	f.click(f.tr("pluginCategories.database"))
	f.see(f.tr("showingPluginsCount", "filtered", 1, "total", 8))
	if !f.says("postgres-tools") || f.says("security-guidance") {
		t.Fatalf("the category shows %q", f.Texts())
	}
	// What is not listed is not installed by "all".
	f.click(f.tr("pluginInstallAllCount", "count", 1))
	f.sends(installLine("postgres-tools@claude-plugins-official"))
	f.click(f.tr("pluginMarketCategory"))
	f.click(f.tr("all"))
	f.see(f.tr("availablePluginsCount", "count", 8))
	if w := f.writes(); len(w) != 1 {
		t.Fatalf("sent %q", w)
	}
}

// closeMarket presses the cross and the button of the footer, 0 and 1, which
// have one name.
func (f fixture) closeMarket(which int) {
	f.t.Helper()
	f.Advance(time.Second)
	var at []ui.Point
	for _, el := range f.AccessAll() {
		if el.Name == f.tr("menu.close") && el.Role == ui.RoleButton {
			at = append(at, el.Bounds.Center())
		}
	}
	if len(at) != 2 {
		f.t.Fatalf("%d ways to close", len(at))
	}
	slices.SortFunc(at, func(a, b ui.Point) int { return cmp.Compare(a.Y, b.Y) })
	f.ClickAt(at[which])
	f.until("the market gone", func() bool { return !f.says(f.tr("pluginMarketTabMarketplaces")) })
}

func TestMarketCloses(t *testing.T) {
	f := open(t, stub.Options{})
	for which := range 2 {
		f.market()
		f.closeMarket(which)
	}
	if w := f.writes(); len(w) != 0 {
		t.Fatalf("closing sent %q", w)
	}
}

func TestMarketGroupsFold(t *testing.T) {
	f := open(t, stub.Options{})
	f.Resize(1200, 2400)
	f.market()
	group := "x/superpowers-marketplace"
	if !f.says("episodic-memory") {
		t.Fatalf("shown %q", f.Texts())
	}
	f.click(group)
	f.until("it folded", func() bool { return !f.says("episodic-memory") })
	f.click(group)
	f.see("episodic-memory")
}

func (f fixture) sourcesTab() {
	f.t.Helper()
	f.click(f.tr("installFromMarket"))
	f.click(f.tr("pluginMarketTabMarketplaces"))
	f.Settle(f.t)
}

func TestSourcesLoadingIsNotEmpty(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.holdReads = "plugins/marketplaces" })
	f.click(f.tr("installFromMarket"))
	f.click(f.tr("pluginMarketTabMarketplaces"))
	f.until("the request", func() bool { return f.count("GET plugins/marketplaces") == 1 })
	f.Advance(time.Second)
	if !f.says(f.tr("marketplaceAddLabel")) || f.says(f.tr("marketplaceNoneTitle")) {
		t.Fatalf("loading shows %q", f.Texts())
	}
}

func TestSourcesEmpty(t *testing.T) {
	f := open(t, stub.Options{Empty: true})
	f.sourcesTab()
	f.see(f.tr("marketplaceNoneTitle"))
	// There is nothing to refresh.
	f.Click(f.tr("marketplaceRefreshAll"))
	f.Advance(200 * time.Millisecond)
	if w := f.writes(); len(w) != 0 {
		t.Fatalf("sent %q", w)
	}
}

func TestAddMarketplace(t *testing.T) {
	f := open(t, stub.Options{})
	f.sourcesTab()
	f.click(f.tr("marketplaceAddSubmit"))
	f.click(f.tr("marketplaceAddLabel"))
	f.Type("   ")
	f.Key(0, ui.KeyEnter)
	f.Advance(200 * time.Millisecond)
	if w := f.writes(); len(w) != 0 {
		t.Fatalf("a blank source sent %q", w)
	}
	f.set(func() { f.fails["POST plugins/marketplaces"] = "Failed to add marketplace 'acme/marketplace'" })
	f.Type("acme/marketplace ")
	f.Key(0, ui.KeyEnter)
	body := `POST plugins/marketplaces {"source":"acme/marketplace","scope":"global","sparse":[]}`
	f.sends(body)
	f.see("Failed to add marketplace 'acme/marketplace'")
	// What was typed is still there, for another try.
	f.click(f.tr("pluginMarketTabPlugins"))
	f.click(f.tr("pluginMarketTabMarketplaces"))
	f.set(func() { clear(f.fails) })
	f.click(f.tr("marketplaceAddSubmit"))
	f.sends(body, body)
	f.see(f.tr("marketplaceAdded", "name", "acme-marketplace"))
}

func TestPendingAddIsSentOnce(t *testing.T) {
	f := open(t, stub.Options{})
	f.sourcesTab()
	hold := make(chan struct{})
	f.set(func() { f.hold = hold })
	f.click(f.tr("marketplaceAddLabel"))
	f.Type("acme/marketplace")
	f.click(f.tr("marketplaceAddSubmit"))
	f.until("the request", func() bool { return len(f.writes()) == 1 })
	f.Click(f.tr("marketplaceAddSubmit"))
	f.Key(0, ui.KeyEnter)
	f.Advance(200 * time.Millisecond)
	if n := len(f.writes()); n != 1 {
		t.Fatalf("sent %d times", n)
	}
	close(hold)
	f.see(f.tr("marketplaceAdded", "name", "acme-marketplace"))
}

func TestMarketplaceRows(t *testing.T) {
	var revealed []string
	reveal = func(path string) { revealed = append(revealed, path) }
	f := open(t, stub.Options{})
	f.sourcesTab()
	if _, ok := f.AccessNamed(f.tr("marketplaceRemove") + " claude-plugins-official"); ok {
		t.Fatal("the official marketplace can be removed")
	}
	f.click("obra/superpowers-marketplace")
	if got := f.OpenedURLs(); !slices.Equal(got, []string{"https://github.com/obra/superpowers-marketplace"}) {
		t.Fatalf("opened %q", got)
	}
	// The recorded folder is not on this machine.
	f.click("/Users/dev/社群市集")
	f.see("社群市集: ") // the system's reason follows the path
	if len(revealed) != 0 {
		t.Fatalf("revealed %q", revealed)
	}

	f.click(f.tr("marketplaceRefresh") + " superpowers-marketplace")
	f.see(f.tr("marketplaceUpdatedOne", "name", "superpowers-marketplace"))
	f.click(f.tr("marketplaceRefreshAll"))
	f.see(f.tr("marketplaceUpdatedCount", "count", 3))
	f.click(f.tr("marketplaceRemove") + " superpowers-marketplace")
	f.see(f.tr("marketplaceRemoved", "name", "superpowers-marketplace"))
	f.sends(
		"POST plugins/marketplaces/superpowers-marketplace/update",
		"POST plugins/marketplaces/claude-plugins-official/update",
		"DELETE plugins/marketplaces/superpowers-marketplace",
	)
}

func TestMarketplaceFailures(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.fails["GET plugins/marketplaces"] = "claude CLI is not installed or not on PATH" })
	f.click(f.tr("installFromMarket"))
	f.click(f.tr("pluginMarketTabMarketplaces"))
	f.see("claude CLI is not installed or not on PATH")
	f.set(func() { clear(f.fails); f.fails["superpowers-marketplace"] = "no such marketplace" })
	f.click(f.tr("retry"))
	f.Settle(t)
	f.click(f.tr("marketplaceRemove") + " superpowers-marketplace")
	f.see(f.tr("marketplaceRemoveFailed", "name", "superpowers-marketplace"))
	f.see("no such marketplace")

	// A reading that fails later keeps the rows.
	f.set(func() { clear(f.fails); f.fails["GET plugins/marketplaces"] = "registry is locked" })
	f.click(f.tr("marketplaceRefreshAll"))
	f.see("registry is locked")
	f.see("obra/superpowers-marketplace")
}

func TestUpdatedTitle(t *testing.T) {
	v := &view{e: &page.Env{T: i18n.Load("en")}}
	for message, want := range map[string]string{
		"updated successfully (version: 1.3.0)":    "v1.3.0",
		"updated successfully (version: v1.3.0)":   "v1.3.0",
		"updated successfully (version: a1b2c3d4)": "#a1b2c3d4",
	} {
		got := v.updatedTitle(api.CCPluginUpdateResponse{Message: message, RestartRequired: true}, "0.1.0")
		if !strings.Contains(got, " "+want) || strings.Contains(got, "vv") || strings.Contains(got, "v#") {
			t.Errorf("updatedTitle(%q) = %q, want %q", message, got, want)
		}
	}
}

func TestCompactCount(t *testing.T) {
	for _, c := range []struct {
		n    int64
		lang string
		want string
	}{
		{7, "en", "7"}, {1234, "en", "1.2K"}, {15000, "en", "15K"}, {128400, "en", "128K"}, {999950, "en", "1M"},
		{9800, "zh-Hant", "9800"}, {128400, "zh-Hant", "13萬"}, {15000, "zh-Hant", "1.5萬"}, {96200, "zh-Hans", "9.6万"},
	} {
		if got := compactCount(c.n, c.lang); got != c.want {
			t.Errorf("compactCount(%d, %s) = %q, want %q", c.n, c.lang, got, c.want)
		}
	}
}

func TestMarketLayoutAndFooterStaysStill(t *testing.T) {
	f := open(t, stub.Options{})
	f.Resize(1200, 600)
	f.Advance(100 * time.Millisecond)
	f.set(func() { f.fails["GET plugins-market"] = "market down" })
	f.click(f.tr("installFromMarket"))
	f.see(f.tr("pluginMarket"))
	f.see("market down")

	// The market dialog stays 80% of the 600px window across error, data, and
	// no-match states, so tabs, search, and footer never shift.
	dialogY := func() (float32, float32, float32) {
		var dialogH, searchY, closeY float32
		for _, a := range f.AccessAll() {
			if a.Role == ui.RoleDialog && a.Name == f.tr("pluginMarket") {
				dialogH = a.Bounds.H
			}
			if a.Role == ui.RoleTextField && a.Name == f.tr("searchPlugins") && a.Bounds.X > 100 && a.Bounds.Y > 80 {
				searchY = a.Bounds.Y
			}
			if a.Role == ui.RoleButton && a.Name == f.tr("menu.close") && a.Bounds.Y > 400 {
				closeY = a.Bounds.Y
			}
		}
		return dialogH, searchY, closeY
	}
	errH, errSearchY, errCloseY := dialogY()
	if errH < 475 || errH > 485 {
		t.Fatalf("market dialog height = %v on 600px window, want ~480", errH)
	}
	f.set(func() { clear(f.fails) })
	f.click(f.tr("retry"))
	f.see("code-review")
	dataH, dataSearchY, dataCloseY := dialogY()
	if dataH != errH || dataSearchY != errSearchY || dataCloseY != errCloseY {
		t.Fatalf("shifted between error (%v,%v,%v) and data (%v,%v,%v)", errH, errSearchY, errCloseY, dataH, dataSearchY, dataCloseY)
	}
	// Disabled at zero selected.
	if btn, ok := f.AccessByRole(ui.RoleButton, f.tr("pluginInstallSelectedCount", "count", 0)); !ok || !btn.Disabled {
		t.Fatalf("install selected button at 0 should be disabled: %+v", btn)
	}
	// No-match search keeps the exact same geometry.
	f.click(f.tr("searchPlugins"))
	f.Type("zzzzz")
	f.see(f.tr("noPluginsFound"))
	noneH, noneSearchY, noneCloseY := dialogY()
	if noneH != dataH || noneSearchY != dataSearchY || noneCloseY != dataCloseY {
		t.Fatalf("shifted on no-match (%v,%v,%v) vs data (%v,%v,%v)", noneH, noneSearchY, noneCloseY, dataH, dataSearchY, dataCloseY)
	}
	// Sources tab keeps the same footer close Y.
	f.click(f.tr("pluginMarketTabMarketplaces"))
	f.Settle(t)
	_, _, srcCloseY := dialogY()
	if srcCloseY != dataCloseY {
		t.Fatalf("footer shifted on sources tab: %v vs %v", srcCloseY, dataCloseY)
	}
}

func TestScopeLabelsTranslated(t *testing.T) {
	v := &view{e: &page.Env{T: i18n.Load("zh-Hant")}}
	for raw, want := range map[string]string{
		"global":  "全域",
		"project": "專案",
		"local":   "本機",
	} {
		if got := v.scopeLabel(raw); got != want {
			t.Errorf("scopeLabel(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestTrashLastAndSwitchesLineUp(t *testing.T) {
	f := open(t, stub.Options{})
	sw, ok1 := f.AccessByRole(ui.RoleSwitch, f.tr("disablePlugin"))
	tr, ok2 := f.AccessByRole(ui.RoleButton, f.tr("uninstallPlugin"))
	if !ok1 || !ok2 {
		t.Fatalf("missing detail switch/trash: %v %v", ok1, ok2)
	}
	if tr.Bounds.X <= sw.Bounds.X {
		t.Fatalf("detail trash (%v) should be right of switch (%v)", tr.Bounds.X, sw.Bounds.X)
	}
	// In Codex market, a built-in row without trash keeps its room so its switch
	// lines up with a removable row's switch.
	f.click("Codex")
	f.see("review-kit")
	f.click(f.tr("installFromMarket"))
	f.see("review-kit")
	if _, ok := f.AccessByRole(ui.RoleSwitch, f.tr("disablePlugin")+" browser"); !ok {
		f.click("openai-bundled")
	}
	swBuiltIn, okA := f.AccessByRole(ui.RoleSwitch, f.tr("disablePlugin")+" browser")
	swRemovable, okB := f.AccessByRole(ui.RoleSwitch, f.tr("disablePlugin")+" review-kit")
	if !okA || !okB {
		t.Fatalf("missing codex market switches: %v %v", okA, okB)
	}
	if swBuiltIn.Bounds.X != swRemovable.Bounds.X {
		t.Fatalf("switches misaligned: built-in X=%v, removable X=%v", swBuiltIn.Bounds.X, swRemovable.Bounds.X)
	}
}

func TestPluginSwitchKeepsElementAndSlidesBackOnFailure(t *testing.T) {
	f := open(t, stub.Options{})
	hold := make(chan struct{})
	f.set(func() {
		f.hold = hold
		f.fails["POST plugins/disable"] = "write denied"
	})
	sw, ok := f.AccessByRole(ui.RoleSwitch, f.tr("disablePlugin"))
	if !ok {
		t.Fatal("missing disable switch")
	}
	f.ClickAt(sw.Bounds.Center())
	f.Advance(16 * time.Millisecond)
	if !f.Animating() {
		t.Fatal("switch did not animate over optimistic rebuild")
	}
	// Let the initial slide finish while the request is still in flight.
	f.Advance(500 * time.Millisecond)
	if f.Animating() {
		t.Fatal("switch still animating after settling")
	}
	// Fail the write: the optimistic cache rolls back and the switch slides back.
	close(hold)
	f.until("failure toast", func() bool { return f.says("write denied") })
	f.Advance(16 * time.Millisecond)
	if !f.Animating() {
		t.Fatal("switch did not slide back on failure")
	}
	f.Advance(500 * time.Millisecond)
	if _, ok := f.AccessByRole(ui.RoleSwitch, f.tr("disablePlugin")); !ok {
		t.Fatal("switch did not return to enabled state")
	}
}

func TestPluginMcpValuesMasked(t *testing.T) {
	f := open(t, stub.Options{})
	f.see("figma-bridge")
	noLeak := func(secret string) {
		t.Helper()
		if f.HasText(secret) {
			t.Fatalf("hidden value %q leaked into Texts: %q", secret, f.Texts())
		}
		for _, a := range f.AccessAll() {
			if strings.Contains(a.Name, secret) || strings.Contains(a.Description, secret) || strings.Contains(a.Value, secret) {
				t.Fatalf("hidden value %q leaked into AccessInfo: %+v", secret, a)
			}
		}
	}

	// Scroll down to MCP servers section so all buttons are laid out.
	f.Wheel(ui.Point{X: 800, Y: 500}, 0, 2000, true, 0)
	f.Advance(200 * time.Millisecond)
	f.see("FIGMA_TOKEN")
	f.see("LOG_LEVEL")
	f.see("Authorization")
	f.see("••••••••")
	noLeak("${FIGMA_TOKEN}")
	noLeak("Bearer ${DESIGN_TOKEN}")

	// Copy config still copies real unmasked env values while hidden.
	f.click(f.tr("copyConfig") + " figma-bridge")
	f.see(f.tr("copyConfigSuccess"))
	if clip := f.Clipboard(); !strings.Contains(clip, `"${FIGMA_TOKEN}"`) {
		t.Fatalf("copyConfig did not copy real value: %q", clip)
	}

	// Reveal one env value only; header and other env stay hidden.
	showFigma := f.tr("showValue", "name", "FIGMA_TOKEN")
	if btn, ok := f.AccessByRole(ui.RoleButton, showFigma); !ok || !btn.Focusable {
		t.Fatalf("reveal button missing or not focusable: %+v", btn)
	}
	f.click(showFigma)
	f.see("${FIGMA_TOKEN}")
	f.see(f.tr("hideValue", "name", "FIGMA_TOKEN"))
	noLeak("Bearer ${DESIGN_TOKEN}")

	// Background refresh keeps the revealed row open.
	f.Env.Changed()
	f.Advance(200 * time.Millisecond)
	f.see("${FIGMA_TOKEN}")
	noLeak("Bearer ${DESIGN_TOKEN}")

	// Switching to another plugin and coming back hides again.
	f.click("context7")
	f.see("Up-to-date documentation lookup for any library")
	f.click("frontend-design")
	f.see("figma-bridge")
	noLeak("${FIGMA_TOKEN}")
}

// A plugin just installed gets its check with a motion, once: where it is
// offered, or, when the list has it first, where it is installed.
func TestInstalledCheckMovesInOnce(t *testing.T) {
	const id = "code-review@claude-plugins-official"
	for _, listed := range []bool{false, true} {
		t.Run(map[bool]string{false: "offered", true: "listed first"}[listed], func(t *testing.T) {
			f := open(t, stub.Options{})
			f.market()
			list := `{"plugins":[{"id":"` + id + `","name":"code-review","version":"1","enabled":true,"scopes":[],"source_info":{"label":"x"}}]}`
			if listed {
				f.set(func() { f.answers["plugins"] = list })
			}
			f.click(f.tr("install") + " code-review")
			row := func() bool {
				_, ok := f.AccessNamed(f.tr("disablePlugin") + " code-review")
				return ok
			}
			if listed {
				f.until("the installed row", row)
			}
			f.see(f.tr("pluginInstalled", "id", id))
			check := func() bool { _, ok := f.AccessNamed(f.tr("installed") + " code-review"); return ok }
			if check() {
				t.Fatal("the check is there before its time")
			}
			for range 200 {
				if f.Advance(16 * time.Millisecond); check() {
					break
				}
			}
			if !check() || !f.Animating() {
				t.Fatalf("check shown %v, moving %v", check(), f.Animating())
			}
			f.Advance(300 * time.Millisecond)
			if f.Animating() {
				t.Fatal("it goes on moving")
			}
			if listed {
				return
			}
			// The list has it later: the check goes on, and does not move again.
			f.set(func() { f.answers["plugins"] = list })
			f.Env.Queries.PluginsWritten()
			f.until("the installed row", row)
			at, _ := f.AccessNamed(f.tr("installed") + " code-review")
			shot := func() (out []color.RGBA) {
				im := f.Image()
				for x := range int(at.Bounds.W) {
					out = append(out, im.RGBAAt(int(at.Bounds.X)+x, int(at.Bounds.Center().Y)))
				}
				return out
			}
			early := shot()
			f.Advance(time.Second)
			if late := shot(); !check() || !slices.Equal(early, late) {
				t.Errorf("in the installed row the check is shown %v and moves from %v to %v", check(), early, late)
			}
		})
	}
}

// A refresh keeps its button, and with it the focus, while it turns.
func TestUpdateKeepsTheFocus(t *testing.T) {
	for _, c := range []struct {
		name string
		open func(f fixture) string
	}{
		{"plugin", func(f fixture) string { return f.tr("updatePlugin") }},
		{"marketplace", func(f fixture) string {
			f.sourcesTab()
			return f.tr("marketplaceRefresh") + " superpowers-marketplace"
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := open(t, stub.Options{})
			button := c.open(f)
			hold := make(chan struct{})
			defer close(hold)
			f.set(func() { f.hold = hold })
			if err := f.Focus(button); err != nil {
				t.Fatal(err)
			}
			f.Key(0, ui.KeyEnter)
			f.until("the request", func() bool { return len(f.writes()) == 1 })
			f.Advance(time.Second)
			if !f.Focused(button) || !f.Animating() {
				t.Errorf("focused %v, turning %v", f.Focused(button), f.Animating())
			}
			f.Key(0, ui.KeyEnter)
			f.Advance(200 * time.Millisecond)
			if n := len(f.writes()); n != 1 {
				t.Errorf("sent %d times", n)
			}
		})
	}
}

func TestBarLeavesTheLastPlugin(t *testing.T) {
	f := open(t, stub.Options{})
	f.click(f.tr("multiSelect"))
	f.click("frontend-design")
	pagetest.ChecksLastRow(t, f.Tester, 160, "superpowers", true)
}

// What was shown is that value: another in its place is hidden.
func TestNewPluginValueIsMasked(t *testing.T) {
	f := open(t, stub.Options{})
	f.see("figma-bridge")
	detail := func(value string) {
		read := f.count("GET plugins/detail")
		f.set(func() {
			f.answers["plugins/detail"] = `{"id":"frontend-design@claude-plugins-official","name":"frontend-design","version":"1","enabled":true,"scopes":[],"source_info":{"label":"x"},"provided_skills":[],
				"mcp_config":{"servers":[{"name":"figma-bridge","transport_type":"stdio","command":"npx","args":[],"env":{"FIGMA_TOKEN":"` + value + `"}}]}}`
		})
		f.Env.Queries.PluginsWritten()
		f.until("the detail", func() bool { return f.count("GET plugins/detail") > read })
		f.Settle(t)
	}
	detail("old-token")
	f.click(f.tr("showValue", "name", "FIGMA_TOKEN"))
	f.see("old-token")
	detail("old-token")
	f.see("old-token")
	detail("new-token")
	f.see(f.tr("showValue", "name", "FIGMA_TOKEN"))
	if f.says("new-token") {
		t.Error("the new value shows unasked")
	}
	// Once hidden, an earlier value that comes back is hidden too.
	f.click(f.tr("showValue", "name", "FIGMA_TOKEN"))
	f.see("new-token")
	f.click(f.tr("hideValue", "name", "FIGMA_TOKEN"))
	detail("old-token")
	if f.says("old-token") {
		t.Error("the earlier value shows again unasked")
	}
}

// installedListIn is the plugins read once only name@market is installed.
func installedListIn(name, marketplace string) string {
	return `{"plugins":[{"id":"` + name + `@` + marketplace + `","name":"` + name + `","version":"1","enabled":true,"scopes":[{"scope":"global","version":"1"}],"source_info":{"label":"x"}}]}`
}

// installedList is the plugins read once only name is installed.
func installedList(name string) string {
	return installedListIn(name, "claude-plugins-official")
}

// removes takes the only plugin off in the market.
func (f fixture) removes(name string) {
	f.t.Helper()
	f.until("a trash button", func() bool { _, ok := f.AccessNamed(f.tr("uninstallPlugin") + " " + name); return ok })
	f.click(f.tr("uninstallPlugin") + " " + name)
	f.set(func() { f.answers["plugins"] = `{"plugins":[]}` })
	f.click(f.tr("uninstall"))
	f.until("an empty list", func() bool { _, ok := f.AccessNamed(f.tr("uninstallPlugin") + " " + name); return !ok })
}

// What was installed and removed while a batch waited for it is not installed by
// the batch again.
func TestBatchSkipsWhatWasRemovedMeanwhile(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()
	hold := make(chan struct{})
	f.set(func() { f.hold = hold })
	f.click(f.tr("pluginInstallAllCount", "count", 4))
	f.until("the first request", func() bool { return len(f.writes()) == 1 })
	f.set(func() {
		f.hold = nil // which only the first waits for
		f.answers["plugins"] = installedList("security-guidance")
	})
	f.click(f.tr("install") + " security-guidance")
	f.removes("security-guidance")
	close(hold)
	f.until("the end of the batch", func() bool {
		return slices.Contains(f.writes(), installLine("episodic-memory@superpowers-marketplace"))
	})
	n := 0
	for _, line := range f.writes() {
		if line == installLine("security-guidance@claude-plugins-official") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("installed %d times: %q", n, f.writes())
	}
}

// An install may end after its answer was given up on. The tick is spent all the
// same, and does not come back once the plugin is removed.
func TestFailedInstallThatWorkedLosesItsTick(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()
	f.set(func() {
		f.fails[`plugins/install {"plugin_id":"code-review@`] = "timed out"
		f.answers["plugins"] = installedList("code-review")
	})
	f.click(f.tr("select") + " code-review")
	f.click(f.tr("select") + " security-guidance")
	f.click(f.tr("pluginInstallSelectedCount", "count", 2))
	f.see("timed out")
	f.removes("code-review")
	f.click(f.tr("select") + " postgres-tools")
	sent := len(f.writes())
	f.click(f.tr("pluginInstallSelectedCount", "count", 1))
	f.until("the install", func() bool { return len(f.writes()) > sent })
	if got := f.writes()[sent]; got != installLine("postgres-tools@claude-plugins-official") {
		t.Errorf("sent %q", got)
	}
}

func threeMarketPlugins() string {
	entry := func(name string, installs int) string {
		return fmt.Sprintf(`{"id":"%s@m","name":"%s","marketplace":"m","description":"","category":"","installs":%d}`, name, name, installs)
	}
	return "[" + entry("one", 3) + "," + entry("two", 2) + "," + entry("three", 1) + "]"
}

// A plugin installed from the market and then uninstalled can be installed
// again without leaving the page, whichever uninstall entry point was used.
func TestMarketUninstallAllowsReinstall(t *testing.T) {
	const id = "code-review@claude-plugins-official"
	for _, way := range []string{"market row", "detail", "bulk"} {
		t.Run(way, func(t *testing.T) {
			f := open(t, stub.Options{})
			f.market()
			f.set(func() { f.answers["plugins"] = installedList("code-review") })
			f.click(f.tr("install") + " code-review")
			f.until("installed check", func() bool {
				_, ok := f.AccessNamed(f.tr("installed") + " code-review")
				return ok
			})
			switch way {
			case "market row":
				f.removes("code-review")
			case "detail":
				f.closeMarket(1)
				f.until("detail uninstall", func() bool {
					_, ok := f.AccessNamed(f.tr("uninstallPlugin"))
					return ok
				})
				f.click(f.tr("uninstallPlugin"))
				f.set(func() { f.answers["plugins"] = `{"plugins":[]}` })
				f.click(f.tr("uninstall"))
				f.see(f.tr("pluginUninstalled"))
				f.until("empty list", func() bool { return f.says(f.tr("noPluginsInstalled")) })
				f.click(f.tr("installFromMarket"))
			case "bulk":
				f.closeMarket(1)
				f.click(f.tr("multiSelect"))
				f.click("code-review")
				f.click(f.tr("deleteSelected"))
				f.set(func() { f.answers["plugins"] = `{"plugins":[]}` })
				f.click(f.tr("deleteSelected"))
				f.see(f.tr("pluginsUninstalled", "count", 1))
				f.until("empty list", func() bool { return f.says(f.tr("noPluginsInstalled")) })
				f.click(f.tr("installFromMarket"))
			}
			f.until("install button back", func() bool {
				btn, ok := f.AccessNamed(f.tr("install") + " code-review")
				return ok && !btn.Disabled
			})
			if _, ok := f.AccessNamed(f.tr("installed") + " code-review"); ok {
				t.Fatal("installed check still shown after uninstall")
			}
			sent := len(f.writes())
			f.click(f.tr("install") + " code-review")
			f.until("second install", func() bool { return len(f.writes()) > sent })
			if got := f.writes()[sent]; got != installLine(id) {
				t.Fatalf("sent %q, want %q", got, installLine(id))
			}
		})
	}
}

// In a batch of three, if the last queued plugin is installed by itself and
// uninstalled before its turn, the batch skips it while leaving it installable.
func TestMarketBatchOfThreeDropsUninstalledLast(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() {
		f.answers["plugins"] = `{"plugins":[]}`
		f.answers["plugins-market"] = threeMarketPlugins()
	})
	f.Env.Queries.PluginsWritten()
	f.click(f.tr("installFromMarket"))
	f.see(f.tr("pluginInstallAllCount", "count", 3))

	hold := make(chan struct{})
	f.set(func() { f.hold = hold })
	f.click(f.tr("pluginInstallAllCount", "count", 3))
	f.until("first install", func() bool { return len(f.writes()) == 1 })

	f.set(func() {
		f.hold = nil
		f.answers["plugins"] = installedListIn("three", "m")
	})
	f.click(f.tr("install") + " three")
	f.removes("three")
	f.until("three installable again", func() bool {
		btn, ok := f.AccessNamed(f.tr("install") + " three")
		return ok && !btn.Disabled
	})

	close(hold)
	f.see(f.tr("pluginInstalled", "id", "two@m"))
	f.Advance(time.Second)
	time.Sleep(100 * time.Millisecond)
	f.Advance(time.Second)

	n := 0
	for _, line := range f.writes() {
		if line == installLine("three@m") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("three@m installed %d times: %q", n, f.writes())
	}
	if btn, ok := f.AccessNamed(f.tr("install") + " three"); !ok || btn.Disabled {
		t.Fatalf("three should remain installable: ok=%v btn=%+v", ok, btn)
	}
}

// After a confirmed uninstall, the plugin's old tick is cleared so "Install
// selected" does not count or reinstall it.
func TestMarketUninstallClearsTickAndSelectedCount(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()

	hold := make(chan struct{})
	f.set(func() {
		f.hold = hold
		f.holdPath = "plugins/install"
	})
	f.click(f.tr("select") + " security-guidance")
	f.see(f.tr("pluginInstallSelectedCount", "count", 1))

	// Tick code-review while its install is in flight so its tick is true when
	// the uninstall runs.
	f.click(f.tr("install") + " code-review")
	f.until("install in flight", func() bool { return len(f.writes()) == 1 })
	f.click(f.tr("select") + " code-review")

	f.set(func() {
		f.holdPath = ""
		f.answers["plugins"] = installedList("code-review")
	})
	close(hold)
	f.removes("code-review")

	f.until("code-review installable again", func() bool {
		btn, ok := f.AccessNamed(f.tr("install") + " code-review")
		return ok && !btn.Disabled
	})
	// Only security-guidance remains counted; code-review's tick was cleared.
	f.see(f.tr("pluginInstallSelectedCount", "count", 1))
	sent := len(f.writes())
	f.click(f.tr("pluginInstallSelectedCount", "count", 1))
	f.until("selected installed", func() bool { return len(f.writes()) > sent })
	f.Advance(200 * time.Millisecond)
	if got := f.writes()[sent:]; !slices.Equal(got, []string{installLine("security-guidance@claude-plugins-official")}) {
		t.Fatalf("sent %q, want only security-guidance", got)
	}
	if btn, ok := f.AccessByRole(ui.RoleButton, f.tr("pluginInstallSelectedCount", "count", 0)); !ok || !btn.Disabled {
		t.Fatalf("install selected should be disabled at 0: ok=%v btn=%+v", ok, btn)
	}
}

// A failed or timed-out uninstall leaves the market's install state untouched.
func TestFailedUninstallLeavesMarketState(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()
	f.set(func() { f.answers["plugins"] = installedList("code-review") })
	f.click(f.tr("install") + " code-review")
	f.until("installed check", func() bool {
		_, ok := f.AccessNamed(f.tr("installed") + " code-review")
		return ok
	})
	f.set(func() {
		f.fails["plugins/uninstall"] = "timed out"
		f.answers["plugins"] = `{"plugins":[]}`
	})
	f.click(f.tr("uninstallPlugin") + " code-review")
	f.click(f.tr("uninstall"))
	f.see("timed out")
	f.until("row no longer listed as installed", func() bool {
		_, ok := f.AccessNamed(f.tr("uninstallPlugin") + " code-review")
		return !ok
	})
	if _, ok := f.AccessNamed(f.tr("installed") + " code-review"); !ok {
		t.Fatal("failed uninstall cleared the installed check")
	}
	if _, ok := f.AccessNamed(f.tr("install") + " code-review"); ok {
		t.Fatal("failed uninstall re-enabled the install button")
	}
}

// An uninstall that completes while an install of the same plugin is in flight
// does not clear its installing state.
func TestUninstallWhileInstallInFlightKeepsInstallingState(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()
	hold := make(chan struct{})
	f.set(func() {
		f.hold = hold
		f.holdPath = "plugins/install"
	})
	f.click(f.tr("install") + " code-review")
	f.until("install in flight", func() bool { return len(f.writes()) == 1 })

	// Suppose another scope was installed so uninstall succeeds while install is
	// still running.
	f.set(func() { f.answers["plugins"] = installedList("code-review") })
	f.Env.Queries.PluginsWritten()
	f.removes("code-review")

	f.until("available row back", func() bool {
		_, ok := f.AccessNamed(f.tr("install") + " code-review")
		return ok
	})
	btn, ok := f.AccessNamed(f.tr("install") + " code-review")
	if !ok || !btn.Disabled {
		t.Fatalf("in-flight install should stay disabled: ok=%v btn=%+v", ok, btn)
	}
	sent := len(f.writes())
	f.Click(f.tr("install") + " code-review")
	f.Advance(200 * time.Millisecond)
	if len(f.writes()) != sent {
		t.Fatalf("in-flight install allowed a second request: %q", f.writes())
	}

	close(hold)
	f.until("installed check after in-flight finishes", func() bool {
		_, ok := f.AccessNamed(f.tr("installed") + " code-review")
		return ok
	})
}

// Uninstalling during the minInstalling grace period clears the pending timer
// so the check mark never comes back after the uninstall.
func TestUninstallDuringMinInstallingGraceClearsState(t *testing.T) {
	f := open(t, stub.Options{})
	f.market()
	f.set(func() { f.answers["plugins"] = installedList("code-review") })
	f.click(f.tr("install") + " code-review")
	f.removes("code-review")
	f.Advance(2 * time.Second)
	if _, ok := f.AccessNamed(f.tr("installed") + " code-review"); ok {
		t.Fatal("stale minInstalling timer marked uninstalled plugin as installed")
	}
	if btn, ok := f.AccessNamed(f.tr("install") + " code-review"); !ok || btn.Disabled {
		t.Fatalf("install button should be enabled: ok=%v btn=%+v", ok, btn)
	}
}

// In a bulk uninstall where one plugin succeeds and another fails, the removed
// plugin is installable from the market at once while the failed one is not.
func TestBulkUninstallPartlyFailsClearsRemovedOnly(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.answers["plugins"] = `{"plugins":[]}` })
	f.Env.Queries.PluginsWritten()
	f.until("empty list", func() bool { return f.says(f.tr("noPluginsInstalled")) })

	twoInstalled := `{"plugins":[` +
		`{"id":"code-review@claude-plugins-official","name":"code-review","version":"1","enabled":true,"scopes":[{"scope":"global","version":"1"}],"source_info":{"label":"x"}},` +
		`{"id":"security-guidance@claude-plugins-official","name":"security-guidance","version":"1","enabled":true,"scopes":[{"scope":"global","version":"1"}],"source_info":{"label":"x"}}` +
		`]}`
	f.market()
	f.set(func() { f.answers["plugins"] = installedList("code-review") })
	f.click(f.tr("install") + " code-review")
	f.until("code-review installed", func() bool {
		_, ok := f.AccessNamed(f.tr("installed") + " code-review")
		return ok
	})
	f.set(func() { f.answers["plugins"] = twoInstalled })
	f.click(f.tr("install") + " security-guidance")
	f.until("security-guidance installed", func() bool {
		_, ok := f.AccessNamed(f.tr("installed") + " security-guidance")
		return ok
	})
	f.closeMarket(1)

	f.click(f.tr("multiSelect"))
	f.click("code-review")
	f.click("security-guidance")
	f.click(f.tr("deleteSelected"))
	f.set(func() {
		f.fails[`"security-guidance@claude-plugins-official"`] = "Failed to uninstall plugin"
		f.answers["plugins"] = installedList("security-guidance")
	})
	f.click(f.tr("deleteSelected"))
	f.see("security-guidance@claude-plugins-official (global): Failed to uninstall plugin")
	f.click(f.tr("cancel"))
	f.click(f.tr("doneSelecting"))

	f.market()
	if btn, ok := f.AccessNamed(f.tr("install") + " code-review"); !ok || btn.Disabled {
		t.Fatalf("removed plugin should be installable again: ok=%v btn=%+v", ok, btn)
	}
	if _, ok := f.AccessNamed(f.tr("installed") + " code-review"); ok {
		t.Fatal("removed plugin still has installed check mark")
	}
	if _, ok := f.AccessNamed(f.tr("uninstallPlugin") + " security-guidance"); !ok {
		t.Fatal("failed plugin should still be installed")
	}
}

// Reinstalling a plugin that removes it and then fails to install clears its
// market state so it can be installed from the market at once; failing at
// uninstall changes nothing.
func TestReinstallFailureMarketState(t *testing.T) {
	reinstallable := `{"plugins":[{"id":"code-review@claude-plugins-official","name":"code-review","version":"1","enabled":true,"scopes":[{"scope":"global","version":"1"}],"source_info":{"label":"x","can_reinstall":true}}]}`

	t.Run("removed then install fails allows market install", func(t *testing.T) {
		f := open(t, stub.Options{})
		f.set(func() { f.answers["plugins"] = `{"plugins":[]}` })
		f.Env.Queries.PluginsWritten()
		f.until("empty list", func() bool { return f.says(f.tr("noPluginsInstalled")) })

		f.market()
		f.set(func() { f.answers["plugins"] = reinstallable })
		f.click(f.tr("install") + " code-review")
		f.until("code-review installed", func() bool {
			_, ok := f.AccessNamed(f.tr("installed") + " code-review")
			return ok
		})
		f.closeMarket(1)

		f.set(func() {
			f.fails["plugins/install"] = "Failed to install plugin"
			f.answers["plugins"] = `{"plugins":[]}`
		})
		f.click(f.tr("reinstallPlugin"))
		f.click(f.tr("reinstall"))
		f.see("Failed to install plugin")
		f.until("plugin gone from list", func() bool { return f.says(f.tr("noPluginsInstalled")) })

		f.market()
		if btn, ok := f.AccessNamed(f.tr("install") + " code-review"); !ok || btn.Disabled {
			t.Fatalf("plugin removed during failed reinstall should be installable: ok=%v btn=%+v", ok, btn)
		}
		if _, ok := f.AccessNamed(f.tr("installed") + " code-review"); ok {
			t.Fatal("stale installed check remained after reinstall removed plugin")
		}
	})

	t.Run("uninstall fails leaves market state untouched", func(t *testing.T) {
		f := open(t, stub.Options{})
		f.set(func() { f.answers["plugins"] = `{"plugins":[]}` })
		f.Env.Queries.PluginsWritten()
		f.until("empty list", func() bool { return f.says(f.tr("noPluginsInstalled")) })

		f.market()
		f.set(func() { f.answers["plugins"] = reinstallable })
		f.click(f.tr("install") + " code-review")
		f.until("code-review installed", func() bool {
			_, ok := f.AccessNamed(f.tr("installed") + " code-review")
			return ok
		})
		f.closeMarket(1)

		f.set(func() {
			f.fails["plugins/uninstall"] = "Failed to uninstall plugin"
			f.answers["plugins"] = `{"plugins":[]}`
		})
		f.click(f.tr("reinstallPlugin"))
		f.click(f.tr("reinstall"))
		f.see("Failed to uninstall plugin")
		f.until("list refreshed", func() bool { return f.says(f.tr("noPluginsInstalled")) })

		f.market()
		if _, ok := f.AccessNamed(f.tr("installed") + " code-review"); !ok {
			t.Fatal("failed uninstall during reinstall cleared the installed check")
		}
		if _, ok := f.AccessNamed(f.tr("install") + " code-review"); ok {
			t.Fatal("failed uninstall during reinstall re-enabled the install button")
		}
	})
}
