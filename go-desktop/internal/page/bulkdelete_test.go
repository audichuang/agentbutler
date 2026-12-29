package page_test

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

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/pagetest"
	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

// The dialog names what was checked as it opened: a server added to the list
// since must not go along, and one that has gone is not asked for.
func TestBulkDeleteTakesWhatItWasOpenedWith(t *testing.T) {
	var mu sync.Mutex
	var writes, reads []string
	busy, overlapped := false, false
	refused := "/agents/codex/mcps/db"
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v1")
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			if !strings.HasSuffix(path, "/holders") {
				stub.New(stub.Options{Page: "mcp"}).ServeHTTP(w, r)
				return
			}
			mu.Lock()
			reads = append(reads, strings.Split(path, "/")[2])
			mu.Unlock()
			managed := `"claude"`
			if strings.Contains(path, "/foreign/") {
				managed = ""
			}
			io.WriteString(w, `{"managed":[`+managed+`],"unmanaged":[],"all":[]}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		overlapped = overlapped || busy
		busy = true
		for _, name := range []string{"pdf", "foreign", "late"} {
			if strings.Contains(string(body), `"name":"`+name+`"`) {
				path += " " + name
			}
		}
		writes = append(writes, path)
		fails := refused != "" && path == refused
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		busy = false
		mu.Unlock()
		if fails {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":"read only"}`)
			return
		}
		io.WriteString(w, `{"success":true,"outcome":"removed","scopes":[]}`)
	}))
	t.Cleanup(api.Close)
	upstream, err := url.Parse(api.URL)
	if err != nil {
		t.Fatal(err)
	}
	p := pagetest.Open(t, "/", func(*page.Env, *ui.Route) {}, stub.Options{Page: "mcp", Upstream: upstream}, nil)

	group := func(kind, name string, agents ...string) logic.DeleteGroup {
		g := logic.DeleteGroup{Key: name, ResourceType: kind}
		for _, agent := range agents {
			g.Items = append(g.Items, logic.DeleteItem{Name: name, Agent: agent, Source: "global"})
		}
		return g
	}
	checked := []logic.DeleteGroup{
		group("mcp", "db", "claude", "codex"), group("mcp", "gone", "claude"), group("skill", "pdf", "claude"), group("skill", "foreign", "codex"),
	}
	groups := func() []logic.DeleteGroup { return checked }
	b := page.NewBulkDelete(p.Env, "", groups, groups)
	wait := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !ok(); {
			if time.Now().After(deadline) {
				t.Fatalf("no %s", what)
			}
			p.Advance(20 * time.Millisecond)
		}
	}
	read := func() bool { return !b.Holders().Reading }
	done, told := false, false
	failed := p.Env.T.T("bulkDeleteFailedItems", "count", 2, "items", "db (codex): read only\nforeign: "+p.Env.T.T("bulkDeleteKept"))
	run := func() (sent, asked []string) {
		t.Helper()
		mu.Lock()
		writes, reads = nil, nil
		mu.Unlock()
		b.Run(func() { done = true })
		// The message goes away by itself, and may do so while a slow machine still reads.
		wait("end of the run", func() bool {
			told = told || p.HasText(failed)
			return !b.Pending.Peek() && read()
		})
		mu.Lock()
		defer mu.Unlock()
		return writes, reads
	}

	b.Start()
	if !b.Blocked() {
		t.Error("it deletes before it knows who has the skills")
	}
	wait("holders", read)
	checked = []logic.DeleteGroup{
		group("mcp", "db", "claude", "codex", "cursor"), group("mcp", "late", "claude"), checked[2], checked[3], group("skill", "late", "claude"),
	}
	if got := b.Names(); !slices.Equal(got, []string{"db", "pdf", "foreign"}) {
		t.Errorf("it names %q", got)
	}
	sent, asked := run()
	if want := []string{"/agents/claude/mcps/db", "/agents/codex/mcps/db", "/skills/by-name pdf"}; !slices.Equal(sent, want) {
		t.Errorf("sent %q, want %q", sent, want)
	}
	if overlapped {
		t.Error("two deletes ran at once")
	}
	if done {
		t.Error("it closes with something left")
	}
	wait(failed, func() bool { return told || p.HasText(failed) })
	// Who has the rest is asked again, but not of a skill that has gone.
	if !slices.Equal(asked, []string{"foreign"}) {
		t.Errorf("asked who has %q", asked)
	}

	mu.Lock()
	refused = ""
	mu.Unlock()
	checked = []logic.DeleteGroup{group("mcp", "db", "codex"), group("skill", "pdf", "claude")}
	if sent, _ = run(); !slices.Equal(sent, []string{"/agents/codex/mcps/db"}) || !done {
		t.Errorf("the second time sent %q, done %v", sent, done)
	}
}

// Another program gives the skill to Codex while the first try fails: the
// second one is still only for who had it as the dialog opened.
func TestBulkDeleteRetryTakesFromNoOneNew(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method != http.MethodGet:
			body, _ := io.ReadAll(r.Body)
			sent = append(sent, string(body))
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":"read only"}`)
		case !strings.HasSuffix(r.URL.Path, "/holders"):
			stub.New(stub.Options{Page: "mcp"}).ServeHTTP(w, r)
		case len(sent) == 0:
			io.WriteString(w, `{"managed":["claude","gemini"],"unmanaged":[],"all":["claude","gemini"]}`)
		default:
			io.WriteString(w, `{"managed":["claude","codex","gemini"],"unmanaged":[],"all":["claude","codex","gemini"]}`)
		}
	}))
	t.Cleanup(server.Close)
	upstream, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	p := pagetest.Open(t, "/", func(*page.Env, *ui.Route) {}, stub.Options{Page: "mcp", Upstream: upstream}, nil)
	checked := []logic.DeleteGroup{{Key: "pdf", ResourceType: "skill", Items: []logic.DeleteItem{{Name: "pdf", Agent: "claude", Source: "global"}}}}
	groups := func() []logic.DeleteGroup { return checked }
	b := page.NewBulkDelete(p.Env, "", groups, groups)
	idle := func() {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); b.Pending.Peek() || b.Holders().Reading; {
			if time.Now().After(deadline) {
				t.Fatal("it does not end")
			}
			p.Advance(20 * time.Millisecond)
		}
	}
	b.Start()
	idle()
	for range 2 {
		b.Run(func() { t.Error("it says all went") })
		idle()
	}
	mu.Lock()
	defer mu.Unlock()
	// Gemini has no row, but had the skill from the start.
	if len(sent) != 2 || !strings.Contains(sent[0], `"agents":["claude","gemini"]`) || sent[1] != sent[0] {
		t.Errorf("sent %q", sent)
	}
}

// The first answer counts, not the first try; and an agent that has become
// managed since still needs its box.
func TestBulkDeleteKeepsToTheFirstAnswer(t *testing.T) {
	const had = `{"managed":["claude"],"unmanaged":["codex"],"all":[]}`
	const has = `{"managed":["claude","codex","gemini"],"unmanaged":[],"all":[]}`
	var mu sync.Mutex
	var sent []string
	reads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method != http.MethodGet:
			body, _ := io.ReadAll(r.Body)
			sent = append(sent, string(body))
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":"read only"}`)
		case !strings.HasSuffix(r.URL.Path, "/holders"):
			stub.New(stub.Options{Page: "mcp"}).ServeHTTP(w, r)
		default:
			switch reads++; reads {
			case 1:
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, `{"error":"disk on fire"}`)
			case 2:
				io.WriteString(w, had)
			default:
				io.WriteString(w, has)
			}
		}
	}))
	t.Cleanup(server.Close)
	upstream, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	p := pagetest.Open(t, "/", func(*page.Env, *ui.Route) {}, stub.Options{Page: "mcp", Upstream: upstream}, nil)
	checked := []logic.DeleteGroup{{Key: "pdf", ResourceType: "skill", Items: []logic.DeleteItem{{Name: "pdf", Agent: "claude", Source: "global"}}}}
	groups := func() []logic.DeleteGroup { return checked }
	b := page.NewBulkDelete(p.Env, "", groups, groups)
	idle := func() {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); b.Pending.Peek() || b.Holders().Reading; {
			if time.Now().After(deadline) {
				t.Fatal("it does not end")
			}
			p.Advance(20 * time.Millisecond)
		}
	}
	b.Start()
	idle()
	if b.Holders().Err == nil || !b.Blocked() {
		t.Fatal("the first read did not fail")
	}
	b.Read()
	idle()
	for range 2 {
		b.Run(func() { t.Error("it says all went") })
		idle()
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 2 || !strings.Contains(sent[0], `"agents":["claude"]`) || sent[1] != sent[0] {
		t.Errorf("sent %q", sent)
	}
	if got := b.Unmanaged(); !slices.Equal(got, []string{p.Env.Agents().Name("codex")}) {
		t.Errorf("the box is about %q", got)
	}
}
