package parity

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/skill/lock"
)

// Two aghub processes that change one file of the user's at the same time both
// get their change in, which the Rust build does not promise.

// whileAsking repeats calls against url until run is done.
func whileAsking(t *testing.T, s *sandbox, url string, calls []apiCall, run func()) {
	t.Helper()
	done := make(chan struct{})
	var asking sync.WaitGroup
	asking.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-done:
				return
			default:
			}
			if a := ask(t, s, url, calls[i%len(calls)]); a.status >= 300 {
				t.Errorf("%s: %+v", calls[i%len(calls)].request, a)
				return
			}
		}
	})
	defer asking.Wait()
	defer close(done)
	run()
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestCodexConfigKeepsBothWriters(t *testing.T) {
	s := apiSandbox(t, tempBase(t), "g")
	defer s.wipe()
	s.write(filepath.Join(s.Home, ".codex", "config.toml"), "model = \"o3\"\n\n[mcp_servers.build]\ncommand = \"make\"\n")
	url, _ := startAPI(t, s, goBin, "0")
	const n = 15
	whileAsking(t, s, url, []apiCall{
		send("POST /agents/codex/mcps/build/disable", ""),
		send("POST /agents/codex/mcps/build/enable", ""),
	}, func() {
		for i := range n {
			if r := s.exec(goBin, line(fmt.Sprintf("-a codex add mcps -n srv%d --command run", i))...); r.code != 0 {
				t.Error(r)
			}
		}
	})
	text := fileText(t, filepath.Join(s.Home, ".codex", "config.toml"))
	for i := range n {
		if !strings.Contains(text, fmt.Sprintf("[mcp_servers.srv%d]", i)) {
			t.Errorf("srv%d was added and is lost", i)
		}
	}
}

func TestClaudeSettingsKeepBothWriters(t *testing.T) {
	s := apiSandbox(t, tempBase(t), "g")
	defer s.wipe()
	install := filepath.ToSlash(s.Home) + "/.claude/plugins/cache/mk/kit/1.2.3"
	pluginHome(map[string][]reply{"plugin list --json": {{Out: encode([]obj{
		installed("kit@mk", "user", true, install), installed("two@mk", "user", true, install),
	})}}})(s)
	other, _ := startAPI(t, s, goBin, "0")
	plugin, _ := startAPI(t, s, goBin, "0")
	path := filepath.Join(s.Home, ".claude", "settings.json")
	whileAsking(t, s, other, []apiCall{
		send("POST /plugins/config", `{"plugin_id":"two@mk","config":"{\"z\":\"two\"}"}`), send("DELETE /plugins/config?plugin_id=two%40mk", ""),
	}, func() {
		for i := range 30 {
			a := ask(t, s, plugin, send("POST /plugins/config", fmt.Sprintf(`{"plugin_id":"kit@mk","config":"{\"z\":\"try%d\"}"}`, i)))
			if text := fileText(t, path); a.status != 200 || !strings.Contains(text, fmt.Sprintf(`"try%d"`, i)) {
				t.Errorf("config %d is lost: %+v\n%s", i, a, text)
			}
		}
	})
}

// claudeLog is the fake claude's record of being asked for the plugins.
var claudeLog = regexp.MustCompile(`(?m)^<ROOT>/claude/log .*\n`)

// Where another process holds the mutation lock, which Rust does not look at
// for the first two files, the write is refused and changes nothing.
func TestConfigWritesWhileLocked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("one home per write, but Windows has the one real profile")
	}
	base := tempBase(t)
	state := filepath.Join(base, "state")
	t.Setenv("XDG_STATE_HOME", state)
	calls := []apiCall{
		send("POST /plugins/config", `{"plugin_id":"kit@mk","config":"{}"}`),
		send("DELETE /plugins/config?plugin_id=kit%40mk", ""),
		send("PUT /agents/disabled", `{"agents":["codex"]}`),
	}
	commands := []string{
		"agents disable zed --json", "-a codex add mcps -n a -c run --json", "-a opencode add mcps -n a -c run --json",
	}
	var sides []*sandbox
	scopes := []lock.Scope{lock.Global}
	for i := range len(calls) + len(commands) {
		s := apiSandbox(t, base, fmt.Sprint("g", i))
		s.Vars["XDG_STATE_HOME"] = state
		pluginHome(nil)(s)
		sides = append(sides, s)
		scopes = append(scopes, lock.Project(s.Home))
	}
	defer sides[0].wipe()
	held, err := lock.Acquire("parity", scopes...)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	var all sync.WaitGroup
	for i, s := range sides {
		// One server each: in one, they would queue up behind each other.
		var url string
		if i < len(calls) {
			url, _ = startAPI(t, s, goBin, "0")
		}
		files := func() string { return claudeLog.ReplaceAllString(s.writeTree(), "") }
		before := files()
		all.Go(func() {
			var name, answer string
			if i < len(calls) {
				a := ask(t, s, url, calls[i])
				name, answer = calls[i].request, fmt.Sprint(a.status, a.body)
			} else {
				name = commands[i-len(calls)]
				r := s.exec(goBin, line(name)...)
				answer = fmt.Sprint(r.code+408, r.stdout)
			}
			if !strings.HasPrefix(answer, "409") || !strings.Contains(answer, "SKILL_MUTATION_LOCK_BUSY") {
				t.Errorf("%s: %s", name, answer)
			}
			if after := files(); after != before {
				t.Errorf("%s changed files\n%s", name, lineDiff(before, after))
			}
		})
	}
	all.Wait()
}

// A full disk leaves the old config whole, and nothing beside it.
func TestConfigDiskFull(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	big := `{"mcpServers":{"old":{"command":"old"}},"history":"` + strings.Repeat("l", 6<<20) + `"}`
	s := newSandbox(t, tempBase(t), "g")
	path := filepath.Join(s.Home, ".claude.json")
	s.write(path, big)
	s.Vars[asCLI] = oracleVersion
	// 4096 blocks are 2 or 4 MiB, by shell: short of the config.
	r := s.exec("/bin/sh", "-c", `trap "" XFSZ; ulimit -f 4096; exec "$@"`, "sh", goBin, "update", "mcps", "old", "-c", "other")
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "File too large (os error 27)") {
		t.Errorf("%+v", r)
	}
	if left := fileText(t, path); left != big {
		t.Errorf("%d of %d bytes are left", len(left), len(big))
	}
	if beside, err := filepath.Glob(filepath.Join(s.Home, ".claude.json*")); err != nil || len(beside) != 1 {
		t.Errorf("beside the config: %v, %v", beside, err)
	}
}
