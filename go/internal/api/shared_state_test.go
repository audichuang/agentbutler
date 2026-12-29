package api

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/keyring"
	"github.com/audichuang/agentbutler/go/internal/model"
)

type memoryRing map[string]string

func (m memoryRing) Get(_, user string) (string, error) {
	if v, ok := m[user]; ok {
		return v, nil
	}
	return "", keyring.ErrNotFound
}
func (m memoryRing) Set(_, user, secret string) error { m[user] = secret; return nil }
func (m memoryRing) Delete(_, user string) error      { delete(m, user); return nil }
func (m memoryRing) Close()                           {}

// Two aghub processes share the keyring: neither may write back what it read
// before the other saved a token.
func TestCredentialsOfAnotherProcessSurvive(t *testing.T) {
	ring := memoryRing{}
	open := func() (keyring.Keyring, error) { return ring, nil }
	a, b := &credentialStore{open: open}, &credentialStore{open: open}
	if _, err := b.read(); err != nil {
		t.Fatal(err)
	}
	add := func(s *credentialStore, id string) {
		t.Helper()
		if err := s.update(func(all *bundle) error {
			all.Credentials = append(all.Credentials, credential{ID: id})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	add(a, "theirs")
	add(b, "mine")
	got, err := (&credentialStore{open: open}).read()
	if err != nil || len(got.Credentials) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
}

// A broken MCP file says nothing about the skills of its agent: calling them
// unread offered to delete ones in use.
func TestABrokenMcpFileHidesNoSkill(t *testing.T) {
	s, _ := testServer(t, &fakeRing{})
	home := os.Getenv("HOME")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".agentbutler", "used", "SKILL.md"), "---\nname: used\ndescription: d\n---\n")
	write(filepath.Join(home, ".codex", "skills", "used", "SKILL.md"), "---\nname: used\ndescription: d\n---\n")
	write(filepath.Join(home, ".codex", "config.toml"), "a = [")
	if code, body := call(s, "GET", "/agents/codex/mcps?scope=global", ""); code == 200 {
		t.Fatalf("fixture: the config is not broken: %s", body)
	}
	if code, body := call(s, "GET", "/skills/withheld?scope=global", ""); code != 200 || strings.Contains(body, "used") {
		t.Errorf("offered to delete a skill in use: %d %s", code, body)
	}
	if _, body := call(s, "GET", "/agents/all/skills?scope=global", ""); !strings.Contains(body, "used") {
		t.Errorf("the skill is not listed: %s", body)
	}
}

// Folder names keep only a-z and digits, so every Chinese name shares one.
func TestASecondNameInOneFolderIsRefused(t *testing.T) {
	s, _ := testServer(t, &fakeRing{})
	if code, body := call(s, "POST", "/agents/claude/skills", `{"name":"會議紀錄","content":"a"}`); code != 201 {
		t.Fatal(code, body)
	}
	code, body := call(s, "POST", "/agents/claude/skills", `{"name":"翻譯助手","content":"b"}`)
	if code != 409 || !strings.Contains(body, model.CodeSkillFolderTaken) || !strings.Contains(body, "會議紀錄") {
		t.Error(code, body)
	}
	// From a folder it answered "already installed".
	from := filepath.Join(t.TempDir(), "helper")
	if err := os.MkdirAll(from, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(from, "SKILL.md"), []byte("---\nname: 翻譯助手\ndescription: d\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body = call(s, "POST", "/agents/claude/skills/import", `{"path":"`+filepath.ToSlash(from)+`"}`)
	if code != 409 || !strings.Contains(body, model.CodeSkillFolderTaken) {
		t.Error(code, body)
	}
}

// The app words this one itself; the CLI's --json keeps the code of Rust.
func TestTheAppHasACodeOfItsOwn(t *testing.T) {
	err := model.InvalidConfig("one file")
	err.APICode = model.CodeSharedFile
	if status, body := errorReply(err); status != 400 || body.Code != "SHARED_FILE" || body.Error != "one file" || err.Code != "INVALID_CONFIG" {
		t.Errorf("%d %+v", status, body)
	}
}

// A copied file whose name was not changed: the first was written or deleted,
// whichever was meant.
func TestTwoFilesOfOneSubAgent(t *testing.T) {
	s, _ := testServer(t, nil)
	dir := filepath.Join(os.Getenv("HOME"), ".claude", "agents")
	files := map[string]string{
		"one.md":  "---\nname: twin\ndescription: d\n---\nONE\n",
		"two.md":  "---\nname: twin\ndescription: d\n---\nTWO\n",
		"solo.md": "---\nname: solo\ndescription: d\nmodel: opus\n---\nS\n",
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range [][3]string{
		{"DELETE", "/agents/claude/sub-agents/twin?scope=global&confirm=true", ""},
	} {
		if code, out := call(s, c[0], c[1], c[2]); code < 400 || !strings.Contains(out, "one.md") || !strings.Contains(out, "two.md") {
			t.Errorf("%s %s: %d %s", c[0], c[1], code, out)
		}
	}
	for name, text := range files {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != text {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	if _, out := call(s, "GET", "/sub-agents/native?scope=global", ""); !strings.Contains(out, "solo") || strings.Contains(out, "twin") {
		t.Errorf("native: %s", out)
	}
	if code, out := call(s, "DELETE", "/agents/claude/sub-agents/solo?scope=global&confirm=true", ""); code != 200 {
		t.Errorf("%d %s", code, out)
	}
}

// Fields the app does not know made a rename fail, and half of it stay.
func TestRenameKeepsNativeFields(t *testing.T) {
	s, _ := testServer(t, nil)
	home := os.Getenv("HOME")
	toml := filepath.Join(home, ".codex", "config.toml")
	claude := filepath.Join(home, ".claude.json")
	for path, text := range map[string]string{
		toml: "# top\n[mcp_servers.half]\ncommand = \"npx\" # why\nargs = [\"x\"]\nstartup_timeout_sec = 30\n\n" +
			"[mcp_servers.half.tools.search]\napproval_mode = \"approve\"\n\n[mcp_servers.other]\ncommand = \"o\"\n",
		claude: `{"mcpServers":{"half":{"command":"npx","args":["x"],"trust":true},"plain":{"command":"p"}}}`,
	} {
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	if _, out := call(s, "GET", "/mcps/native?scope=global", ""); strings.Count(out, `"half"`) != 2 || strings.Contains(out, "plain") || strings.Contains(out, "other") {
		t.Errorf("native: %s", out)
	}
	for _, agent := range []string{"codex", "claude"} {
		if code, out := call(s, "PUT", "/agents/"+agent+"/mcps/half?scope=global", `{"name":"whole","transport":{"type":"stdio","command":"uvx","args":["x"]}}`); code != 200 {
			t.Fatal(agent, code, out)
		}
	}
	got, _ := os.ReadFile(toml)
	for _, want := range []string{"# top", "[mcp_servers.whole]", "# why", "startup_timeout_sec = 30", "[mcp_servers.whole.tools.search]", `"uvx"`, "[mcp_servers.other]"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
	if strings.Contains(string(got), "half") {
		t.Errorf("the old name stays:\n%s", got)
	}
	got, _ = os.ReadFile(claude)
	if text := string(got); !strings.Contains(text, "whole") || !strings.Contains(text, "trust") || strings.Contains(text, "half") {
		t.Errorf("claude: %s", text)
	}
}

// A folder in an agent's own directory that does not parse was in no list; the
// store's are /skills/health's, linked or not.
func TestUnreadSkillsAreNamed(t *testing.T) {
	s, _ := testServer(t, nil)
	home := os.Getenv("HOME")
	for path, text := range map[string]string{
		".claude/skills/duo":          "---\nname: duo\n---\nno description\n",
		".claude/skills/fine":         "---\nname: fine\ndescription: d\n---\n",
		".claude/skills/group/readme": "",
		".agentbutler/stored":         "no header",
	} {
		dir := filepath.Join(home, filepath.FromSlash(path))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if text == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(home, ".agentbutler", "stored"), filepath.Join(home, ".claude", "skills", "stored")); err != nil && runtime.GOOS != "windows" {
		t.Fatal(err) // Windows may refuse a link; the rest holds without it
	}
	code, out := call(s, "GET", "/skills/unread?scope=global", "")
	if code != 200 || strings.Count(out, "skills") != 1 || !strings.Contains(out, "duo") {
		t.Errorf("%d %s", code, out)
	}
}

// Rust hashes the package as a folder, so every import of one failed.
func TestImportAPackage(t *testing.T) {
	s, _ := testServer(t, &fakeRing{})
	for name, prefix := range map[string]string{"in-a-folder": "wrap/", "at-the-top": ""} {
		path := filepath.Join(t.TempDir(), name+".zip")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		for file, text := range map[string]string{"SKILL.md": "---\nname: " + name + "\ndescription: d\n---\nbody\n", "scripts/a.sh": "echo\n"} {
			h := &zip.FileHeader{Name: prefix + file}
			h.SetMode(0o755)
			w, err := z.CreateHeader(h)
			if err == nil {
				_, err = w.Write([]byte(text))
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := errors.Join(z.Close(), f.Close()); err != nil {
			t.Fatal(err)
		}
		if code, body := call(s, "POST", "/agents/claude/skills/import", `{"path":"`+filepath.ToSlash(path)+`"}`); code != 201 && code != 200 {
			t.Fatal(name, code, body)
		}
		got, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".claude", "skills", name, "scripts", "a.sh"))
		if err != nil || string(got) != "echo\n" {
			t.Errorf("%s: %q %v", name, got, err)
		}
		if info, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".claude", "skills", name, "scripts", "a.sh")); runtime.GOOS != "windows" && (err != nil || info.Mode()&0o100 == 0) {
			t.Errorf("%s: the script no longer runs: %v %v", name, info, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "aghub-package-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// The app renames for each agent that shows the sub-agent, and two may read one
// folder through a link.
func TestRenameInAFolderOfTwoAgents(t *testing.T) {
	s, _ := testServer(t, nil)
	home := os.Getenv("HOME")
	mine := filepath.Join(home, ".claude", "agents")
	if err := os.MkdirAll(mine, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mine, "x.md"), []byte("---\nname: x\ndescription: d\n---\nb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkDir(t, mine, agents.Get(model.OpenCode).SubAgentDir("", model.GlobalOnly))
	const body = `{"name":"y","description":"d2","instruction":"b"}`
	for _, agent := range []string{"claude", "opencode"} {
		if code, out := call(s, "PUT", "/agents/"+agent+"/sub-agents/x?scope=global", body); code != 200 {
			t.Errorf("%s: %d %s", agent, code, out)
		}
	}
	if code, out := call(s, "PUT", "/agents/opencode/sub-agents/x?scope=global", strings.Replace(body, "d2", "d3", 1)); code != 409 {
		t.Errorf("another one of that name: %d %s", code, out)
	}
	if code, out := call(s, "DELETE", "/agents/opencode/sub-agents/y?scope=global&confirm=true", ""); code < 400 || !strings.Contains(out, "claude") {
		t.Errorf("took it from Claude: %d %s", code, out)
	}
	for _, agent := range []string{"claude", "opencode"} {
		if code, out := call(s, "DELETE", "/agents/"+agent+"/sub-agents/y?scope=global&confirm=true&agents=claude,opencode", ""); code != 200 {
			t.Errorf("both, %s: %d %s", agent, code, out)
		}
	}
	if left, _ := os.ReadDir(mine); len(left) != 0 {
		t.Error(left)
	}
}
