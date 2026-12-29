package format

import (
	"testing"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/jsonc"
	"github.com/audichuang/agentbutler/go/internal/model"
)

// The tests of crates/agents/src/format/mod.rs, with the same literals.

func dialect(id model.AgentType) *agents.Dialect { return agents.Get(id).MCP }

func srv() model.McpServer {
	return model.McpServer{Name: "srv", Enabled: true, Transport: stdio("run", nil, nil)}
}

func unmanaged(t *testing.T, id model.AgentType, server model.McpServer, original string) bool {
	t.Helper()
	got, err := UnmanagedSourceFields(dialect(id), server, original)
	if err != nil {
		t.Fatalf("%s %q: %v", id, original, err)
	}
	return got
}

func TestNestedNativeFieldsAndObjectToScalarChangesAreUnrepresented(t *testing.T) {
	parse := func(text string) any {
		v, err := jsonc.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	canonical := parse(`{"transport":{"type":"stdio"}, "enabled":true}`)
	for raw, want := range map[string]bool{
		`{"transport":{"type":"stdio","native":{"mode":"strict"}}}`: true,
		`{"transport":{"type":{"native":"stdio"}}}`:                 true,
		`{"transport":{"type":"stdio"}}`:                            false,
	} {
		if got := hasUnrepresentedShape(parse(raw), canonical); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
}

func TestNativeExtraGuardCoversJSONTOMLAndYAML(t *testing.T) {
	for _, c := range []struct {
		id           model.AgentType
		clean, extra string
	}{
		{"cursor",
			`{"mcpServers":{"srv":{"type":"stdio","command":"run"}}}`,
			`{"mcpServers":{"srv":{"type":"stdio","command":"run","oauth":{"clientId":"x"}}}}`},
		{"codex",
			"[mcp_servers.srv]\ncommand = \"run\"\n",
			"[mcp_servers.srv]\ncommand = \"run\"\nsampling = true\n"},
		{"hermes",
			"mcp_servers:\n  srv:\n    command: run\n",
			"mcp_servers:\n  srv:\n    command: run\n    sampling: true\n"},
		{"mistral",
			"[[mcp_servers]]\nname = \"srv\"\ntransport = \"stdio\"\ncommand = \"run\"\n",
			"[[mcp_servers]]\nname = \"other\"\ntransport = \"stdio\"\ncommand = \"other\"\n[[mcp_servers]]\nname = \"srv\"\ntransport = \"stdio\"\ncommand = \"run\"\nrequired = true\n"},
	} {
		if unmanaged(t, c.id, srv(), c.clean) {
			t.Errorf("%s clean", c.id)
		}
		if !unmanaged(t, c.id, srv(), c.extra) {
			t.Errorf("%s native extra", c.id)
		}
	}
}

func TestEmptyContainersAndLegacyAliasesAreNotUnmanagedFields(t *testing.T) {
	for _, raw := range []string{
		`{"mcpServers":{"srv":{"command":"run","args":[]}}}`,
		`{"mcpServers":{"srv":{"command":"run","env":{}}}}`,
	} {
		if unmanaged(t, "cursor", srv(), raw) {
			t.Error(raw)
		}
	}
	// A non-empty foreign value is still data the model cannot carry.
	if !unmanaged(t, "cursor", srv(), `{"mcpServers":{"srv":{"command":"run","cwd":"/x"}}}`) {
		t.Error("cwd")
	}
	raw := `{"mcpServers":{"srv":{"url":"https://x.test/mcp"}}}`
	servers, err := Parse(dialect("windsurf"), raw)
	if err != nil {
		t.Fatal(err)
	}
	if unmanaged(t, "windsurf", servers[0], raw) {
		t.Error("windsurf url")
	}
}

func TestNativeExtraGuardAcceptsEveryDialectsOwnCleanOutput(t *testing.T) {
	checked := 0
	for _, d := range agents.All {
		if !d.MCPStdio {
			continue
		}
		canonical, err := Serialize(d.MCP, []model.McpServer{srv()}, "")
		if err != nil {
			t.Fatalf("%s: %v", d.ID, err)
		}
		if unmanaged(t, d.ID, srv(), canonical) {
			t.Error(d.ID)
		}
		checked++
	}
	if checked < 20 {
		t.Errorf("only %d agents checked", checked)
	}
}

func TestUnmanagedSourceFieldsNamedLikeNestedOrContainerKey(t *testing.T) {
	stdioEnv := func(name string) model.McpServer {
		return model.McpServer{Name: name, Enabled: true, Transport: stdio("npx", []string{"-y", "env-mcp"}, map[string]string{"FOO": "bar"})}
	}
	remoteHdr := func(name string) model.McpServer {
		return model.McpServer{Name: name, Enabled: true, Transport: remote(model.StreamableHTTP, "https://example.test/mcp", map[string]string{"X": "1"})}
	}
	for _, c := range []struct {
		label  string
		id     model.AgentType
		server model.McpServer
		clean  string
		extra  string
	}{
		{
			"codex env", "codex", stdioEnv("env"),
			"[mcp_servers.env]\ncommand = \"npx\"\nargs = [\"-y\", \"env-mcp\"]\n[mcp_servers.env.env]\nFOO = \"bar\"\n",
			"[mcp_servers.env]\ncommand = \"npx\"\nargs = [\"-y\", \"env-mcp\"]\nstartup_timeout_sec = 30\n[mcp_servers.env.env]\nFOO = \"bar\"\n",
		},
		{
			"codex http_headers", "codex", remoteHdr("http_headers"),
			"[mcp_servers.http_headers]\nurl = \"https://example.test/mcp\"\n[mcp_servers.http_headers.http_headers]\nX = \"1\"\n",
			"[mcp_servers.http_headers]\nurl = \"https://example.test/mcp\"\nstartup_timeout_sec = 30\n[mcp_servers.http_headers.http_headers]\nX = \"1\"\n",
		},
		{
			"codex mcp_servers", "codex", stdioEnv("mcp_servers"),
			"[mcp_servers.mcp_servers]\ncommand = \"npx\"\nargs = [\"-y\", \"env-mcp\"]\n[mcp_servers.mcp_servers.env]\nFOO = \"bar\"\n",
			"[mcp_servers.mcp_servers]\ncommand = \"npx\"\nargs = [\"-y\", \"env-mcp\"]\nstartup_timeout_sec = 30\n[mcp_servers.mcp_servers.env]\nFOO = \"bar\"\n",
		},
		{
			"claude env", "claude", stdioEnv("env"),
			`{"mcpServers":{"env":{"command":"npx","args":["-y","env-mcp"],"env":{"FOO":"bar"}}}}`,
			`{"mcpServers":{"env":{"command":"npx","args":["-y","env-mcp"],"env":{"FOO":"bar"},"cwd":"/x"}}}`,
		},
		{
			"claude headers", "claude", remoteHdr("headers"),
			`{"mcpServers":{"headers":{"type":"http","url":"https://example.test/mcp","headers":{"X":"1"}}}}`,
			`{"mcpServers":{"headers":{"type":"http","url":"https://example.test/mcp","headers":{"X":"1"},"oauth":{"clientId":"x"}}}}`,
		},
		{
			"claude mcpServers", "claude", stdioEnv("mcpServers"),
			`{"mcpServers":{"mcpServers":{"command":"npx","args":["-y","env-mcp"],"env":{"FOO":"bar"}}}}`,
			`{"mcpServers":{"mcpServers":{"command":"npx","args":["-y","env-mcp"],"env":{"FOO":"bar"},"cwd":"/x"}}}`,
		},
		{
			"opencode environment", "opencode", stdioEnv("environment"),
			`{"mcp":{"environment":{"type":"local","command":["npx","-y","env-mcp"],"enabled":true,"environment":{"FOO":"bar"}}}}`,
			`{"mcp":{"environment":{"type":"local","command":["npx","-y","env-mcp"],"enabled":true,"environment":{"FOO":"bar"},"extra":true}}}`,
		},
		{
			"openclaw servers", "openclaw", stdioEnv("servers"),
			`{"mcp":{"servers":{"servers":{"transport":"stdio","command":"npx","args":["-y","env-mcp"],"env":{"FOO":"bar"},"enabled":true}}}}`,
			`{"mcp":{"servers":{"servers":{"transport":"stdio","command":"npx","args":["-y","env-mcp"],"env":{"FOO":"bar"},"enabled":true,"extra":1}}}}`,
		},
		{
			"hermes env", "hermes", stdioEnv("env"),
			"mcp_servers:\n  env:\n    command: npx\n    args: ['-y', env-mcp]\n    env:\n      FOO: bar\n    enabled: true\n",
			"mcp_servers:\n  env:\n    command: npx\n    args: ['-y', env-mcp]\n    env:\n      FOO: bar\n    enabled: true\n    sampling: true\n",
		},
		{
			"mistral env", "mistral", stdioEnv("env"),
			"[[mcp_servers]]\nname = \"env\"\ntransport = \"stdio\"\ncommand = \"npx\"\nargs = [\"-y\", \"env-mcp\"]\n[mcp_servers.env]\nFOO = \"bar\"\n",
			"[[mcp_servers]]\nname = \"env\"\ntransport = \"stdio\"\ncommand = \"npx\"\nargs = [\"-y\", \"env-mcp\"]\nrequired = true\n[mcp_servers.env]\nFOO = \"bar\"\n",
		},
	} {
		t.Run(c.label, func(t *testing.T) {
			if unmanaged(t, c.id, c.server, c.clean) {
				t.Errorf("%s clean: reported unmanaged", c.label)
			}
			if !unmanaged(t, c.id, c.server, c.extra) {
				t.Errorf("%s extra: missed unmanaged native field", c.label)
			}
		})
	}
}
