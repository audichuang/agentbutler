package parity

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const byteOrderMark = "\ufeff"

// sideBySide runs steps with the oracle on one config and with the Go build on
// another, and expects the same answers. after gets both files after each step.
func sideBySide(t *testing.T, path, oracle, got string, steps []string, after func(step, oracle, got string)) {
	t.Helper()
	base := tempBase(t)
	type answer struct {
		result
		file string
	}
	run := func(dir, bin, content string) (out []answer) {
		s := newSandbox(t, base, dir)
		defer s.wipe()
		file := filepath.Join(s.Home, filepath.FromSlash(path))
		s.write(file, content)
		s.write(filepath.Join(s.Home, ".claude", "skills", "a", "SKILL.md"), "---\nname: a\ndescription: d\n---\n")
		for _, step := range steps {
			r := s.exec(bin, words(step)...)
			r.stdout, r.stderr = s.printed(r.stdout), s.printed(r.stderr)
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, answer{r, string(data)})
		}
		return out
	}
	want, have := run("o", oracleBin, oracle), run("g", goBin, got)
	for i, step := range steps {
		if have[i].result != want[i].result {
			t.Errorf("%s:\ngot  %+v\nwant %+v", step, have[i].result, want[i].result)
		}
		after(step, want[i].file, have[i].file)
	}
}

// Rust refuses a JSON config that starts with a byte order mark, as Windows
// PowerShell and older editors write it. Here it reads and writes like the same
// file without one, and keeps the mark.
func TestJSONConfigByteOrderMark(t *testing.T) {
	servers := func(entry string) string { return "{\n  \"mcpServers\": {\n    \"old\": " + entry + "\n  }\n}\n" }
	stdio := "{\n      \"type\": \"stdio\",\n      \"command\": \"old\"\n    }"
	for id, c := range map[string]struct{ path, content string }{
		"claude": {".claude.json", servers(stdio)},
		"cursor": {".cursor/mcp.json", servers(stdio)},
		"opencode": {".config/opencode/opencode.json",
			"{\n  \"mcp\": {\n    \"old\": {\n      \"type\": \"local\",\n      \"command\": [\"old\"],\n      \"enabled\": true\n    }\n  }\n}\n"},
		"openclaw": {".openclaw/openclaw.json",
			"{\n  \"mcp\": {\n    \"servers\": {\n      \"old\": {\n        \"transport\": \"stdio\",\n        \"command\": \"old\",\n        \"enabled\": true\n      }\n    }\n  }\n}\n"},
		"claude empty": {".claude.json", ""},
	} {
		t.Run(id, func(t *testing.T) {
			agent, _, _ := strings.Cut(id, " ")
			a := "-g -a " + agent + " "
			steps := []string{a + "get mcps --json", a + "describe mcps old", a + "add mcps -n new -c run+x -e K=v",
				a + "update mcps old -c other", a + "disable mcps new", a + "delete mcps new",
				a + "delete mcps new --yes", "-g transfer mcp --from-agent " + agent + " --name old --to codex --json", a + "delete mcps old --yes --json"}
			sideBySide(t, c.path, c.content, byteOrderMark+c.content, steps, func(step, oracle, got string) {
				if got != byteOrderMark+oracle {
					t.Errorf("%s left\n%q\nwant\n%q", step, got, byteOrderMark+oracle)
				}
			})
		})
	}
	t.Run("skill-usage", func(t *testing.T) {
		const usage = `{"skillUsage":{"a":{"usageCount":3,"lastUsedAt":1700000000000}}}`
		sideBySide(t, ".claude.json", usage, byteOrderMark+usage, []string{"skill-usage --json"}, func(string, string, string) {})
	})
}

// "enabled = true" is what an enabled Codex server means without it, so it does
// not stand in the way of a new name or of moving the server; Rust takes it for
// a field it would lose. One nobody knows stays through a rename, which Rust
// refuses, and still stops a move.
func TestAPICodexEnabledTrue(t *testing.T) {
	const plain = "[mcp_servers.old]\ncommand = \"npx\"\n"
	const spelled = plain + "enabled = true\n"
	const extra = spelled + "sampling = true\n"
	oracle, version := apiOracle(t)
	const at = "/agents/codex/mcps/"
	rename := send("PUT "+at+"old", `{"name":"fresh"}`)
	move := send("POST /mcps/reconcile", `{"source":{"agent":"codex","scope":"global","name":"old"},"added":["claude"],"removed":["codex"],"confirm":true}`)
	for name, c := range map[string]struct {
		call                apiCall
		oracle, before, got string
		status              int
	}{
		"rename":               {rename, plain, spelled, strings.Replace(spelled, "old", "fresh", 1), 200},
		"move":                 {move, plain, spelled, "", 200},
		"rename unknown field": {rename, plain, extra, strings.Replace(extra, "old", "fresh", 1), 200},
		"move unknown field":   {move, extra, extra, extra, 400},
	} {
		t.Run(name, func(t *testing.T) {
			base := tempBase(t)
			run := func(dir, bin, as, content string) (apiAnswer, string) {
				s := apiSandbox(t, base, dir)
				defer s.wipe()
				file := filepath.Join(s.Home, ".codex", "config.toml")
				s.write(file, content)
				url, _ := startAPI(t, s, bin, as)
				answer := ask(t, s, url, c.call)
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				return answer, string(data)
			}
			want, _ := run("o", oracle, "", c.oracle)
			got, file := run("g", goBin, version, c.before)
			if got != want || got.status != c.status {
				t.Errorf("got  %+v\nwant %+v", got, want)
			}
			if file != c.got {
				t.Errorf("config.toml:\n%s\nwant\n%s", file, c.got)
			}
		})
	}
}

// A server named like an inner map ("env", "http_headers") must still be
// checked at the dialect's server container, not inside its own child table.
func TestReconcileNamedEnvKeepsUnmanagedGuard(t *testing.T) {
	for _, c := range []struct {
		name, config string
	}{
		{"env", "[mcp_servers.env]\ncommand = \"npx\"\nargs = [\"-y\", \"env-mcp\"]\nstartup_timeout_sec = 30\n[mcp_servers.env.env]\nFOO = \"bar\"\n"},
		{"http_headers", "[mcp_servers.http_headers]\nurl = \"https://example.test/mcp\"\nstartup_timeout_sec = 30\n[mcp_servers.http_headers.http_headers]\nX = \"1\"\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fixedDefect(t, put("home/.codex/config.toml", c.config), func(s *sandbox, bin string) string {
				r := s.exec(bin, line("-g reconcile mcp --from-agent codex --name "+c.name+" --add claude --remove codex --yes")...)
				if r.code != 1 || !strings.Contains(r.stdout+r.stderr, "unmanaged fields") {
					return fmt.Sprintf("expected unmanaged-fields refusal: %+v", r)
				}
				if got := s.text("home/.codex/config.toml"); got != c.config {
					return "codex config changed:\n" + got
				}
				if s.has("home/.claude.json") {
					return "claude config was written"
				}
				return ""
			})
		})
	}
}

// An empty env or headers map equals an absent one across dialects: moving a
// server with one, and retrying after a half-finished move, must succeed.
func TestReconcileAndTransferEmptyEnvOrHeaders(t *testing.T) {
	cases := []struct {
		name, claude, codex string
	}{
		{
			"env",
			`{"mcpServers":{"srv":{"command":"npx","args":["-y","foo"],"env":{}}}}`,
			"[mcp_servers.srv]\nargs = [\"-y\", \"foo\"]\ncommand = \"npx\"\n",
		},
		{
			"headers",
			`{"mcpServers":{"srv":{"type":"http","url":"https://example.test/mcp","headers":{}}}}`,
			"[mcp_servers.srv]\nurl = \"https://example.test/mcp\"\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name+" fresh", func(t *testing.T) {
			fixedDefect(t, put("home/.claude.json", c.claude), func(s *sandbox, bin string) string {
				r := s.exec(bin, line("-g reconcile mcp --from-agent claude --name srv --add codex --remove claude --yes")...)
				if r.code != 0 {
					return fmt.Sprintf("reconcile failed: %+v", r)
				}
				if !strings.Contains(s.text("home/.codex/config.toml"), "[mcp_servers.srv]") {
					return "codex missing srv:\n" + s.text("home/.codex/config.toml")
				}
				if strings.Contains(s.text("home/.claude.json"), `"srv"`) {
					return "claude kept srv:\n" + s.text("home/.claude.json")
				}
				return ""
			})
		})
		t.Run(c.name+" retry", func(t *testing.T) {
			seed := all(put("home/.claude.json", c.claude), put("home/.codex/config.toml", c.codex))
			fixedDefect(t, seed, func(s *sandbox, bin string) string {
				if r := s.exec(bin, line("-g transfer mcp --from-agent claude --name srv --to codex")...); r.code != 0 {
					return fmt.Sprintf("transfer retry failed: %+v", r)
				}
				if r := s.exec(bin, line("-g reconcile mcp --from-agent claude --name srv --add codex --remove claude --yes")...); r.code != 0 {
					return fmt.Sprintf("reconcile retry failed: %+v", r)
				}
				if strings.Contains(s.text("home/.claude.json"), `"srv"`) {
					return "claude kept srv after retry:\n" + s.text("home/.claude.json")
				}
				return ""
			})
		})
	}
}

// In a JSONC config with duplicate server keys, the last one is in effect:
// update, disable and delete must act on it, keeping comments and the rest of
// the file.
func TestDuplicateJSONMCPKeys(t *testing.T) {
	const dup = "{\n  // file note\n  \"other\": 1,\n  \"mcpServers\": {\n    \"keep\": {\"command\": \"stay\"}, // keep\n    \"github\": {\"command\": \"old\"},\n    // real github\n    \"github\": {\"command\": \"real\"}\n  }\n}\n"

	t.Run("claude update", func(t *testing.T) {
		fixedDefect(t, put("home/.claude.json", dup), func(s *sandbox, bin string) string {
			if r := s.exec(bin, words("-g -a claude update mcps github --command npx+new")...); r.code != 0 {
				return fmt.Sprintf("update failed: %+v", r)
			}
			r := s.exec(bin, line("-g -a claude get mcps --json")...)
			if r.code != 0 || !strings.Contains(r.stdout, `"command": "npx"`) || strings.Contains(r.stdout, `"command": "real"`) {
				return fmt.Sprintf("update did not take effect: %+v", r)
			}
			text := s.text("home/.claude.json")
			if !strings.Contains(text, `"github": {"command": "old"},`) {
				return "the one not in use changed:\n" + text
			}
			for _, keep := range []string{"// file note", `"other": 1`, `"keep": {"command": "stay"}, // keep`, "// real github"} {
				if !strings.Contains(text, keep) {
					return "lost " + keep + ":\n" + text
				}
			}
			return ""
		})
	})

	t.Run("cline disable", func(t *testing.T) {
		const path = "home/.cline/data/settings/cline_mcp_settings.json"
		fixedDefect(t, put(path, dup), func(s *sandbox, bin string) string {
			if r := s.exec(bin, line("-g -a cline disable mcps github")...); r.code != 0 {
				return fmt.Sprintf("disable failed: %+v", r)
			}
			r := s.exec(bin, line("-g -a cline get mcps --json")...)
			if r.code != 0 || !strings.Contains(r.stdout, `"enabled": false`) || !strings.Contains(r.stdout, `"command": "real"`) {
				return fmt.Sprintf("disable did not take effect: %+v", r)
			}
			text := s.text(path)
			if !strings.Contains(text, `"github": {"command": "old"},`) || !strings.Contains(text, "// real github") {
				return "unexpected file after disable:\n" + text
			}
			return ""
		})
	})

	t.Run("claude delete", func(t *testing.T) {
		s := newSandbox(t, tempBase(t), "g")
		defer s.wipe()
		put("home/.claude.json", dup)(s)
		if r := s.exec(goBin, line("-g -a claude delete mcps github --yes")...); r.code != 0 {
			t.Fatalf("delete failed: %+v", r)
		}
		r := s.exec(goBin, line("-g -a claude get mcps --json")...)
		if r.code != 0 || strings.Contains(r.stdout, `"github"`) || !strings.Contains(r.stdout, `"keep"`) {
			t.Fatalf("github survived delete: %+v", r)
		}
		text := s.text("home/.claude.json")
		if strings.Contains(text, `"github"`) || !strings.Contains(text, "// file note") || !strings.Contains(text, "// keep") {
			t.Fatalf("unexpected file after delete:\n%s", text)
		}
	})
}
