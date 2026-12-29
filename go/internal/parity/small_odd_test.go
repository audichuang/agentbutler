package parity

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
)

func writeZip(t *testing.T, path string, nameAndText ...string) {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(nameAndText); i += 2 {
		w, err := z.Create(nameAndText[i])
		if err == nil {
			_, err = w.Write([]byte(nameAndText[i+1]))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Small leftovers on a user's disk that stopped a whole command.
func TestLeftoversThatStoppedACommand(t *testing.T) {
	want := func(r result, code int, in string) string {
		if out := r.stdout + r.stderr; r.code != code || !strings.Contains(out, in) {
			return fmt.Sprintf("want exit %d and %q: %+v", code, in, r)
		}
		return ""
	}
	const foo = "---\nname: foo\ndescription: d\n---\nbody\n"
	for _, c := range []struct {
		name string
		seed func(s *sandbox)
		run  func(s *sandbox, bin string) string
	}{
		{"a zip with the ._SKILL.md of macOS", func(s *sandbox) {
			writeZip(s.t, s.at("foo.zip"), "foo/._SKILL.md", "\x00\x05\x16\x07", "__MACOSX/foo/._SKILL.md", "x", "foo/SKILL.md", foo)
		}, func(s *sandbox, bin string) string {
			if bad := want(s.exec(bin, "-g", "-a", "claude", "add", "skills", "--from", s.at("foo.zip")), 0, ""); bad != "" {
				return bad
			}
			if s.text("home/"+s.store()+"/foo/SKILL.md") != foo {
				return "the skill is not there"
			}
			return ""
		}},
		{"a link in the skills folder that leads to itself", func(s *sandbox) {
			dirLink(s, skillAt(s, s.at("home/"+s.store()+"/s"), "s"), s.at("home/.claude/skills/s"))
			dirLink(s, s.at("home/.claude/skills/loop"), s.at("home/.claude/skills/loop"))
		}, func(s *sandbox, bin string) string {
			return want(s.exec(bin, line("-g -a claude get skills")...), 0, "s") + want(s.exec(bin, line("-g -a claude delete skills s --yes")...), 0, "removed")
		}},
		{"a link in the skills folder to that folder", func(s *sandbox) {
			dirLink(s, skillAt(s, s.at("home/"+s.store()+"/s"), "s"), s.at("home/.claude/skills/s"))
			dirLink(s, s.at("home/.claude/skills"), s.at("home/.claude/skills/all"))
		}, func(s *sandbox, bin string) string {
			return want(s.exec(bin, line("-g -a claude get skills")...), 0, "s") + want(s.exec(bin, line("-g -a claude delete skills s --yes")...), 0, "removed")
		}},
		{"doctor's prune-lock in a project", func(s *sandbox) {
			inProjectDir(s)
			s.write(s.at("proj/skills-lock.json"), `{"version":1,"skills":{"gone":{"source":"a/b","sourceType":"github","computedHash":"x"}}}`)
		}, func(s *sandbox, bin string) string {
			doctor := s.exec(bin, line("-p doctor")...)
			_, advice, _ := strings.Cut(doctor.stderr, "run `agentbutler ")
			if s.oracle {
				_, advice, _ = strings.Cut(doctor.stderr, "run `aghub-cli ")
			}
			advice, _, _ = strings.Cut(advice, "`")
			return want(s.exec(bin, line(advice)...), 0, "gone")
		}},
		{"an mcp.json with nothing but a comment", func(s *sandbox) {
			s.write(s.at("home/.cursor/mcp.json"), "// mine\n")
		}, func(s *sandbox, bin string) string {
			bad := want(s.exec(bin, "-g", "-a", "cursor", "add", "mcps", "-n", "x", "--command", "echo hi"), 0, "")
			if text := s.text("home/.cursor/mcp.json"); bad == "" && (!strings.HasPrefix(text, "// mine\n") || !strings.Contains(text, `"x"`)) {
				return "written: " + text
			}
			return bad
		}},
		{"a Hermes config with nothing but a comment", func(s *sandbox) {
			s.write(s.at("home/.hermes/config.yaml"), "# mine\n")
		}, func(s *sandbox, bin string) string {
			bad := want(s.exec(bin, "-g", "-a", "hermes", "add", "mcps", "-n", "x", "--command", "echo hi"), 0, "")
			if text := s.text("home/.hermes/config.yaml"); bad == "" && (!strings.HasPrefix(text, "# mine\n") || !strings.Contains(text, "x:")) {
				return "written: " + text
			}
			return bad
		}},
		{"a Codex sub-agent whose name has no letter", func(s *sandbox) {}, func(s *sandbox, bin string) string {
			bad := want(s.exec(bin, "-g", "-a", "codex", "add", "sub-agents", "-n", "🤖", "--description", "d", "--instruction", "b"), 1, "no usable file name")
			if _, err := os.Lstat(s.at("home/.codex/agents/.toml")); err == nil {
				return "a file without a name"
			}
			return bad
		}},
	} {
		t.Run(c.name, func(t *testing.T) { fixedDefect(t, c.seed, c.run) })
	}
}
