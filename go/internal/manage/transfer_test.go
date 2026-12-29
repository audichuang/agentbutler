package manage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/output"
	"github.com/audichuang/agentbutler/go/internal/testhome"
)

func TestMain(m *testing.M) { testhome.Main(m) }

func isolatedHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("AGHUB_DATA_DIR", filepath.Join(dir, "app"))
	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileAndRetryWithEmptyEnvOrHeaders(t *testing.T) {
	cases := []struct {
		name   string
		claude string
		codex  string // already written by a half-finished move
	}{
		{
			name:   "empty env",
			claude: `{"mcpServers":{"srv":{"command":"npx","args":["-y","foo"],"env":{}}}}`,
			codex:  "[mcp_servers.srv]\nargs = [\"-y\", \"foo\"]\ncommand = \"npx\"\n",
		},
		{
			name:   "empty headers",
			claude: `{"mcpServers":{"srv":{"type":"http","url":"https://example.test/mcp","headers":{}}}}`,
			codex:  "[mcp_servers.srv]\nurl = \"https://example.test/mcp\"\n",
		},
	}
	src := Locator{Target: Target{Agent: model.Claude}, Name: "srv"}
	for _, c := range cases {
		t.Run(c.name+" fresh move", func(t *testing.T) {
			home := isolatedHome(t)
			writeFile(t, filepath.Join(home, ".claude.json"), c.claude)
			view, err := ReconcileMCP(src, []model.AgentType{model.Codex}, []model.AgentType{model.Claude}, true, output.Log{})
			if err != nil {
				t.Fatalf("ReconcileMCP: %v", err)
			}
			if view.FailedCount != 0 || view.SuccessCount != 2 {
				t.Fatalf("unexpected reconcile result: %+v", view)
			}
			codexMgr, err := loaded(Target{Agent: model.Codex}, output.Log{})
			if err != nil || codexMgr.MCP("srv") == nil {
				t.Fatalf("codex missing srv after move: err=%v", err)
			}
			claudeMgr, err := loaded(Target{Agent: model.Claude}, output.Log{})
			if err != nil || claudeMgr.MCP("srv") != nil {
				t.Fatalf("claude still has srv after move: err=%v", err)
			}
		})

		t.Run(c.name+" retry after half move", func(t *testing.T) {
			home := isolatedHome(t)
			writeFile(t, filepath.Join(home, ".claude.json"), c.claude)
			writeFile(t, filepath.Join(home, ".codex", "config.toml"), c.codex)

			tx, err := TransferMCP(src, []Target{{Agent: model.Codex}}, output.Log{})
			if err != nil {
				t.Fatalf("TransferMCP: %v", err)
			}
			if tx.FailedCount != 0 || len(tx.Results) != 1 || !tx.Results[0].AlreadyPresent {
				t.Fatalf("expected idempotent transfer: %+v", tx)
			}

			rec, err := ReconcileMCP(src, []model.AgentType{model.Codex}, []model.AgentType{model.Claude}, true, output.Log{})
			if err != nil {
				t.Fatalf("ReconcileMCP retry: %v", err)
			}
			if rec.FailedCount != 0 || rec.SuccessCount != 2 || !rec.Results[0].AlreadyPresent {
				t.Fatalf("unexpected reconcile retry result: %+v", rec)
			}
			claudeMgr, err := loaded(Target{Agent: model.Claude}, output.Log{})
			if err != nil || claudeMgr.MCP("srv") != nil {
				t.Fatalf("claude still has srv after retry: err=%v", err)
			}
		})
	}
}

func TestReconcileStillDetectsRealTargetChange(t *testing.T) {
	home := isolatedHome(t)
	writeFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"srv":{"command":"npx","args":["-y","foo"],"env":{}}}}`)
	src := Locator{Target: Target{Agent: model.Claude}, Name: "srv"}
	plan, err := planMCP(src, []model.AgentType{model.Codex}, []model.AgentType{model.Claude}, output.Log{})
	if err != nil {
		t.Fatalf("planMCP: %v", err)
	}
	if _, err := copyMCP(Target{Agent: model.Codex}, plan.server, output.Log{}); err != nil {
		t.Fatalf("copyMCP: %v", err)
	}
	// Simulate another program changing the copied target before source deletion.
	writeFile(t, filepath.Join(home, ".codex", "config.toml"),
		"[mcp_servers.srv]\nargs = [\"-y\", \"foo\"]\ncommand = \"npx\"\n[mcp_servers.srv.env]\nFOO = \"bar\"\n")
	err = plan.delete(src, Target{Agent: model.Claude}, output.Log{})
	if err == nil || !strings.Contains(err.Error(), "changed in target 'codex' during reconcile; source kept") {
		t.Fatalf("expected concurrent target change error, got %v", err)
	}
	claudeMgr, err := loaded(Target{Agent: model.Claude}, output.Log{})
	if err != nil || claudeMgr.MCP("srv") == nil {
		t.Fatalf("source was not kept after target changed: err=%v", err)
	}
}

func TestTransferStillRejectsRealConflict(t *testing.T) {
	home := isolatedHome(t)
	writeFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"srv":{"command":"npx","env":{"FOO":"bar"}}}}`)
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), "[mcp_servers.srv]\ncommand = \"npx\"\n")
	src := Locator{Target: Target{Agent: model.Claude}, Name: "srv"}
	tx, err := TransferMCP(src, []Target{{Agent: model.Codex}}, output.Log{})
	if err != nil {
		t.Fatalf("TransferMCP preflight: %v", err)
	}
	if tx.FailedCount != 1 || tx.Results[0].Error == nil || !strings.Contains(*tx.Results[0].Error, "Resource already exists") {
		t.Fatalf("expected Resource already exists, got %+v", tx)
	}
}

func TestRenameDuplicateJSONKeyKeepsNativeAndEffectiveEntry(t *testing.T) {
	home := isolatedHome(t)
	cfg := filepath.Join(home, ".claude.json")
	// No comments: renameNative must still rename the effective (last) entry
	// in place and drop the shadowed one so native fields stay intact.
	writeFile(t, cfg, "{\n  \"mcpServers\": {\n    \"github\": {\"command\": \"old\"},\n    \"github\": {\"command\": \"real\", \"oauth\": {\"clientId\": \"x\"}}\n  }\n}\n")
	m := New(model.Claude, "", output.Log{})
	updated, err := m.UpdateMCP("github", func(s *model.McpServer) error {
		s.Name = "gh"
		return nil
	})
	if err != nil {
		t.Fatalf("UpdateMCP rename: %v", err)
	}
	if updated.Name != "gh" || updated.Transport.Command != "real" {
		t.Fatalf("unexpected updated server: %+v", updated)
	}
	data, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, `"github"`) || strings.Contains(text, `"old"`) || !strings.Contains(text, `"gh"`) || !strings.Contains(text, `"oauth"`) {
		t.Fatalf("unexpected config after rename:\n%s", text)
	}
}
