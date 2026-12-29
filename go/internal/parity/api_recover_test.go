package parity

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/testhome"
)

// The API side of recover_test.go, over the same owning packages.
func fixedAPIDefect(t *testing.T, seed func(*sandbox), check func(s *sandbox, call func(apiCall) apiAnswer) string) {
	t.Helper()
	oracle, version := apiOracle(t)
	base := tempBase(t)
	one := func(name, bin, as string) string {
		s := apiSandbox(t, base, name)
		s.oracle = as == ""
		defer s.wipe()
		defer testhome.Unrestrict(filepath.Join(s.Home, s.store()))
		seed(s)
		url, cmd := startAPI(t, s, bin, as)
		defer cmd.Process.Kill()
		session := "" // {SESSION} in a body, as in apiFlow
		return check(s, func(c apiCall) apiAnswer {
			if strings.HasSuffix(c.request, "/skills/git/scan") {
				var a apiAnswer
				a, session = askScan(t, s, url, c, session)
				return a
			}
			c.body = strings.ReplaceAll(c.body, "{SESSION}", session)
			return ask(t, s, url, c)
		})
	}
	if fault := one("g", goBin, version); fault != "" {
		t.Error(fault)
	}
	if fault := one("o", oracle, ""); fault == "" {
		t.Error("the Rust build passes this check")
	} else {
		t.Log("Rust: ", fault)
	}
}

func TestAPICreateOverAnExistingName(t *testing.T) {
	create := send("POST /agents/claude/skills?scope=global", `{"name":"twice","description":"new","content":"new body"}`)
	kept := skillText("twice", "old")
	fixedAPIDefect(t, seededFiles(map[string]string{".agentbutler/twice/SKILL.md": kept}), func(s *sandbox, call func(apiCall) apiAnswer) string {
		a := call(create)
		if s.text("home/.agentbutler/twice/SKILL.md") != kept {
			return "the old skill was overwritten"
		}
		if a.status != 409 || !strings.Contains(a.body, "RESOURCE_EXISTS") {
			return fmt.Sprintf("%+v", a)
		}
		return ""
	})
}

func TestAPIUpdateKilledInTheSwap(t *testing.T) {
	rewrite, dead := map[string]string{"https://fixture.invalid/": newUpstream(t).url}, deadPID
	for _, c := range []apiCall{
		send("POST /skills/apply-update", `{"name":"beta","scope":"global","confirm":true}`, tokens()),
		send("POST /skills/apply-updates", `{"names":["beta"],"source":"https://fixture.invalid/o/r.git","scope":"global","confirm":true}`, tokens()),
	} {
		t.Run(c.request, func(t *testing.T) {
			seed := func(s *sandbox) {
				gitSandbox(s, rewrite)
				killedSwap(t, dead, "home")(s)
			}
			fixedAPIDefect(t, seed, func(s *sandbox, call func(apiCall) apiAnswer) string {
				if a := call(c); !strings.Contains(a.body, `"success":true`) {
					return fmt.Sprintf("%+v", a)
				}
				return clean(s, "home", skillMD("beta", "v2"))
			})
		})
	}
}

func TestAPIDeleteAMasterThatStays(t *testing.T) {
	seed := func(s *sandbox) {
		onlyClaude(s)
		put("home/.agentbutler/a/sub/f", "x")(s)
		skillReadOnly("home/.agentbutler/a/sub", 0o555)(s)
	}
	fixedAPIDefect(t, seed, func(s *sandbox, call func(apiCall) apiAnswer) string {
		for try := 1; try <= 2; try++ {
			a := call(send("DELETE /agents/claude/skills/a?scope=global&confirm=true", ""))
			if strings.Contains(a.body, `"success":true`) {
				return fmt.Sprintf("delete %d: %+v", try, a)
			}
			if !s.has("home/.agentbutler/a/SKILL.md") || !s.has("home/.claude/skills/a") {
				return fmt.Sprintf("delete %d took a part away: %+v", try, a)
			}
		}
		return ""
	})
}

func TestAPIRenameKeepsForeignLink(t *testing.T) {
	seed := func(s *sandbox) {
		foo := skillAt(s, s.at("home/"+s.store()+"/foo"), "foo")
		ext := skillAt(s, s.at("home/ext/bar"), "bar")
		dirLink(s, foo, s.at("home/.claude/skills/foo"))
		dirLink(s, foo, s.at("home/.agents/skills/foo"))
		dirLink(s, ext, s.at("home/.agents/skills/bar"))
	}
	fixedAPIDefect(t, seed, func(s *sandbox, call func(apiCall) apiAnswer) string {
		a := call(send("PUT /agents/claude/skills/foo?scope=global", `{"name":"bar","description":"shared foo"}`))
		if a.status == 200 {
			return fmt.Sprintf("rename into occupied slot succeeded: %+v", a)
		}
		if !s.has("home/.agents/skills/bar") || !s.has("home/"+s.store()+"/foo/SKILL.md") || !s.has("home/.claude/skills/foo") {
			return fmt.Sprintf("rename rollback lost the foreign link or master: %+v", a)
		}
		return ""
	})
}
