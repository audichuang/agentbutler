package format

import (
	"slices"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/model"
)

// One operation on a hand-written file, and the exact file it must leave.
func TestSerializeInPlace(t *testing.T) {
	added := model.McpServer{Name: "two", Enabled: true, Transport: stdio("run", []string{"-y", "p"}, map[string]string{"K": "v"})}
	add := func(s []model.McpServer) []model.McpServer { return append(s, added) }
	remove := func(name string) func([]model.McpServer) []model.McpServer {
		return func(s []model.McpServer) []model.McpServer {
			return slices.DeleteFunc(s, func(m model.McpServer) bool { return m.Name == name })
		}
	}
	first := func(change func(*model.McpServer)) func([]model.McpServer) []model.McpServer {
		return func(s []model.McpServer) []model.McpServer { change(&s[0]); return s }
	}
	disable := first(func(s *model.McpServer) { s.Enabled = false })
	enable := first(func(s *model.McpServer) { s.Enabled = true })
	rename := first(func(s *model.McpServer) { s.Name = "renamed" })

	const codex = "# mine\nmodel = 'o3' # best\n\n# about one\n[mcp_servers.one] # head\ncommand = 'c'\n\n# the rest\n[z]\nb = 0x10\na = 1\n"
	const hermes = "# mine\nmodel:   m # best\nmcp_servers:\n  # about one\n  one: # head\n    command: 'c' # c\n    args: []\n\n# the rest\nz: 0x10\n"
	for _, c := range []struct {
		name   string
		id     model.AgentType
		in     string
		change func([]model.McpServer) []model.McpServer
		want   string
	}{
		{"toml add", "codex", codex, add, strings.Replace(codex, "command = 'c'\n",
			"command = 'c'\n\n[mcp_servers.two]\nargs = [\"-y\", \"p\"]\ncommand = \"run\"\n\n[mcp_servers.two.env]\nK = \"v\"\n", 1)},
		{"toml disable", "codex", codex, disable, strings.Replace(codex, "command = 'c'\n", "command = 'c'\nenabled = false\n", 1)},
		{"toml delete", "codex", codex, remove("one"), "# mine\nmodel = 'o3' # best\n\n# the rest\n[z]\nb = 0x10\na = 1\n"},
		{"toml rename", "codex", codex, rename, strings.Replace(codex, "mcp_servers.one", "mcp_servers.renamed", 1)},
		{"toml first server", "codex", "# only this", add,
			"# only this\n\n[mcp_servers.two]\nargs = [\"-y\", \"p\"]\ncommand = \"run\"\n\n[mcp_servers.two.env]\nK = \"v\""},
		{"toml crlf and bom", "codex", "\ufeff" + strings.ReplaceAll(codex, "\n", "\r\n"), disable,
			"\ufeff" + strings.ReplaceAll(strings.Replace(codex, "command = 'c'\n", "command = 'c'\nenabled = false\n", 1), "\n", "\r\n")},
		{"toml enable drops only the line", "codex", "[mcp_servers.a]\n# why\nenabled = false\ncommand = 'c'", enable,
			"[mcp_servers.a]\n# why\ncommand = 'c'"},
		// Found by TestSerializeKeepsTheRestOfTheFile.
		{"toml rename in a list value", "mistral",
			"mcp_servers = [\n  {name='a', transport='stdio', command='c'}, # a\n  # above b\n  {name='b', transport='stdio', command='c'}, # b\n]\n", rename,
			"mcp_servers = [\n  {name=\"renamed\", transport='stdio', command='c'}, # a\n  # above b\n  {name='b', transport='stdio', command='c'}, # b\n]\n"},
		{"toml last of a list value", "mistral",
			"mcp_servers = [ # list\n  {name='a', transport='stdio', command='c'}, # a\n  # above b\n  {name='b', transport='stdio', command='c'} # b\n]\n", remove("b"),
			"mcp_servers = [ # list\n  {name='a', transport='stdio', command='c'} # a\n]\n"},
		{"toml rename next to a server on one line", "codex",
			"# file\nmodel = \"m\" # mc\n\n# about web\n[mcp_servers.web]\ncommand = \"web\" # web comment\n\n[mcp_servers]\ndb = { command = \"db\" }\n",
			func(s []model.McpServer) []model.McpServer { s[1].Name = "web2"; return s },
			"# file\nmodel = \"m\" # mc\n\n# about web\n[mcp_servers.web2]\ncommand = \"web\" # web comment\n\n[mcp_servers]\ndb = { command = \"db\" }\n"},
		{"toml rename keeps the inside", "codex",
			"[mcp_servers.'web'.env] # e\nK = 'v'\n[mcp_servers.web]\n# why\ncommand = \"web\" # web\nargs = [\n  \"-y\", # yes\n]\n# [mcp_servers.parked]\n# command = \"parked\"\n", rename,
			"[mcp_servers.renamed.env] # e\nK = 'v'\n[mcp_servers.renamed]\n# why\ncommand = \"web\" # web\nargs = [\n  \"-y\", # yes\n]\n# [mcp_servers.parked]\n# command = \"parked\"\n"},
		{"toml delete above a parked server", "codex",
			"model = \"m\"\n\n# about a\n[mcp_servers.a]\n# in a\ncommand = \"a\"\n# [mcp_servers.parked]\n# command = \"parked\"\n", remove("a"),
			"model = \"m\"\n\n# [mcp_servers.parked]\n# command = \"parked\"\n"},
		{"toml comment-like text", "codex", "s = '''\n# x\n'''\n[mcp_servers.a]\ncommand = 'c'\n", remove("a"), "s = '''\n# x\n'''\n"},
		{"toml scattered server", "codex", "[mcp_servers.a]\ncommand = 'c'\n[z]\n# in z\n\n# env of a\n[mcp_servers.a.env]\nK = 'v'\n[y]\n", remove("a"),
			"[z]\n# in z\n\n[y]\n"},
		{"toml dotted", "codex", "mcp_servers.a.command = 'c' # c\n\n# end\n", add,
			"mcp_servers.a.command = 'c' # c\nmcp_servers.two = { args = [\"-y\", \"p\"], command = \"run\", env = { K = \"v\" } }\n\n# end\n"},
		{"yaml add", "hermes", hermes, add, strings.Replace(hermes, "    args: []\n",
			"    args: []\n  two:\n    command: run\n    args:\n    - -y\n    - p\n    env:\n      K: v\n    enabled: true\n", 1)},
		{"yaml disable", "hermes", hermes, disable, strings.Replace(hermes, "    args: []\n", "    args: []\n    enabled: false\n", 1)},
		{"yaml rename", "hermes",
			"mcp_servers:\n  # about\n  alpha: # on name\n    command: 'alpha-cmd' # cmd\n    args:\n    - -y   # yes\n    enabled: true\n  # parked:\n  #   command: p\n", rename,
			"mcp_servers:\n  # about\n  renamed: # on name\n    command: 'alpha-cmd' # cmd\n    args:\n    - -y   # yes\n    enabled: true\n  # parked:\n  #   command: p\n"},
		{"json rename", "cursor",
			"{\n  \"mcpServers\": {\n    // about a\n    \"a\": {\n      // inside\n      \"command\": \"x\" // cmd\n    },\n    // about b\n    \"b\": {\"command\": \"y\"}\n  }\n}", rename,
			"{\n  \"mcpServers\": {\n    // about a\n    \"renamed\": {\n      // inside\n      \"command\": \"x\" // cmd\n    },\n    // about b\n    \"b\": {\"command\": \"y\"}\n  }\n}"},
		{"yaml delete the last", "hermes", hermes, remove("one"), "# mine\nmodel:   m # best\nmcp_servers: {}\n\n# the rest\nz: 0x10\n"},
		{"yaml add to an empty map", "hermes", "mcp_servers: {} # none\nz: 1\n", add,
			"mcp_servers: # none\n  two:\n    command: run\n    args:\n    - -y\n    - p\n    env:\n      K: v\n    enabled: true\nz: 1\n"},
		{"json delete", "cursor", "{\n  \"mcpServers\": {\n    // file note\n\n    // about a\n    \"a\": {\"command\": \"x\"}, // a\n\n    // about b\n    \"b\": {\"command\": \"y\"} // b\n  }\n}", remove("a"),
			"{\n  \"mcpServers\": {\n    // file note\n\n\n    // about b\n    \"b\": {\"command\": \"y\"} // b\n  }\n}"},
	} {
		d := agents.Get(c.id).MCP
		servers, err := Parse(d, c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got, err := Serialize(d, c.change(servers), c.in); err != nil || got != c.want {
			t.Errorf("%s: %v\n--- got\n%s\n--- want\n%s", c.name, err, got, c.want)
		}
	}
}

// Where only a rewrite is right, the file still holds what was meant.
func TestSerializeFallsBackToARewrite(t *testing.T) {
	d := agents.Get("hermes").MCP
	in := "# c\nmcp_servers:\n  a: &a\n    command: run\n  b: *a\n"
	servers, err := Parse(d, in)
	if err != nil {
		t.Fatal(err)
	}
	servers[0].Transport.Command = "other"
	want, err := rewrite(d, servers, in)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Serialize(d, servers, in); err != nil || got != want {
		t.Errorf("%v\n%s\nwant\n%s", err, got, want)
	}
	if Same(d, in, want) || !Same(d, want, "# note\n"+want) {
		t.Error("Same does not tell a changed value from a comment")
	}
}

func TestSerializeDuplicateJSONKeys(t *testing.T) {
	const src = "{\n  // top comment\n  \"other\": 1,\n  \"mcpServers\": {\n    \"keep\": {\"command\": \"stay\"}, // keep\n    \"github\": {\"command\": \"old\"},\n    // effective github\n    \"github\": {\"command\": \"real\", \"oauth\": {\"clientId\": \"x\"}}\n  }\n}\n"

	for _, c := range []struct {
		name   string
		id     model.AgentType
		change func([]model.McpServer) []model.McpServer
		check  func(t *testing.T, out string, parsed []model.McpServer)
	}{
		{
			name: "update claude",
			id:   "claude",
			change: func(s []model.McpServer) []model.McpServer {
				for i := range s {
					if s[i].Name == "github" {
						s[i].Transport.Command = "npx"
						s[i].Transport.Args = []string{"new"}
					}
				}
				return s
			},
			check: func(t *testing.T, out string, parsed []model.McpServer) {
				if len(parsed) != 2 || parsed[1].Name != "github" || parsed[1].Transport.Command != "npx" {
					t.Fatalf("unexpected parsed servers: %+v\n%s", parsed, out)
				}
				for _, want := range []string{"// top comment", `"other": 1`, `"keep": {"command": "stay"}, // keep`, "// effective github", `"oauth"`} {
					if !strings.Contains(out, want) {
						t.Errorf("lost %q:\n%s", want, out)
					}
				}
				if !strings.Contains(out, `"github": {"command": "old"},`) {
					t.Errorf("the one not in use changed:\n%s", out)
				}
			},
		},
		{
			name: "disable cline",
			id:   "cline",
			change: func(s []model.McpServer) []model.McpServer {
				for i := range s {
					if s[i].Name == "github" {
						s[i].Enabled = false
					}
				}
				return s
			},
			check: func(t *testing.T, out string, parsed []model.McpServer) {
				if len(parsed) != 2 || parsed[1].Name != "github" || parsed[1].Enabled || parsed[1].Transport.Command != "real" {
					t.Fatalf("unexpected parsed servers: %+v\n%s", parsed, out)
				}
				if !strings.Contains(out, `"github": {"command": "old"},`) || !strings.Contains(out, "// effective github") {
					t.Errorf("unexpected output:\n%s", out)
				}
			},
		},
		{
			name: "rename claude",
			id:   "claude",
			change: func(s []model.McpServer) []model.McpServer {
				for i := range s {
					if s[i].Name == "github" {
						s[i].Name = "gh"
					}
				}
				return s
			},
			check: func(t *testing.T, out string, parsed []model.McpServer) {
				if len(parsed) != 2 || parsed[1].Name != "gh" || parsed[1].Transport.Command != "real" {
					t.Fatalf("unexpected parsed servers: %+v\n%s", parsed, out)
				}
				if strings.Contains(out, `"github"`) || strings.Contains(out, `"old"`) || !strings.Contains(out, "// effective github") || !strings.Contains(out, `"oauth"`) {
					t.Errorf("unexpected rename output:\n%s", out)
				}
			},
		},
		{
			name: "delete claude",
			id:   "claude",
			change: func(s []model.McpServer) []model.McpServer {
				return slices.DeleteFunc(s, func(m model.McpServer) bool { return m.Name == "github" })
			},
			check: func(t *testing.T, out string, parsed []model.McpServer) {
				if len(parsed) != 1 || parsed[0].Name != "keep" {
					t.Fatalf("github survived delete: %+v\n%s", parsed, out)
				}
				if strings.Contains(out, `"github"`) || strings.Contains(out, `"old"`) || strings.Contains(out, `"real"`) {
					t.Errorf("github bytes survived delete:\n%s", out)
				}
				if !strings.Contains(out, "// top comment") || !strings.Contains(out, "// keep") {
					t.Errorf("comments lost:\n%s", out)
				}
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := agents.Get(c.id).MCP
			servers, err := Parse(d, src)
			if err != nil {
				t.Fatal(err)
			}
			next := c.change(servers)
			out, err := Serialize(d, next, renameNative(d, next, src))
			if err != nil {
				t.Fatal(err)
			}
			reread, err := Parse(d, out)
			if err != nil {
				t.Fatalf("reparse failed: %v\n%s", err, out)
			}
			c.check(t, out, reread)
		})
	}
}
