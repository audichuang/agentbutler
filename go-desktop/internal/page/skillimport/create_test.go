package skillimport_test

import (
	"testing"

	"github.com/audichuang/agentbutler/go-desktop/internal/page"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/skillimport"
	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

func TestCreatePanel(t *testing.T) {
	done, refuse := 0, true
	p, rec := open(t, stub.Options{}, func(e *page.Env) {
		skillimport.CreatePanel(e, skillimport.CreateOptions{OnDone: func() { done++ }})
	}, func(c call) (int, string, bool) {
		return 409, `{"error":"a skill of that name exists","code":"RESOURCE_EXISTS"}`, refuse && c.path == "agents/codex/skills"
	})

	click(t, p, "建立")
	shows(t, p, "請輸入技能名稱。", "請輸入技能描述。")
	if n := len(rec.sent("POST", "agents/claude/skills")); n != 0 {
		t.Fatalf("an empty form sent %d requests", n)
	}

	fill(t, p, "技能名稱", "  release-notes  ")
	fill(t, p, "描述", "寫發版說明")
	fill(t, p, "內容", "# Steps")
	fill(t, p, "相依工具", "Read, ,Bash ")
	click(t, p, "建立")
	wait(t, p, "every answer", func() bool { return p.HasText("已經有同名但內容不同的項目") })

	first := rec.sent("POST", "agents/claude/skills")
	if len(first) != 1 || first[0].query != "scope=global" {
		t.Fatalf("claude got %+v", first)
	}
	same(t, body(first[0]), `{"name":"release-notes","description":"寫發版說明","author":null,"version":null,"content":"# Steps","tools":["Read","Bash"]}`)
	// Every agent is picked, and the two that share a folder are asked once.
	if a, b := len(rec.sent("POST", "agents/gemini/skills")), len(rec.sent("POST", "agents/opencode/skills")); a != 1 || b != 0 {
		t.Errorf("gemini got %d requests and opencode %d, want 1 and 0", a, b)
	}
	shows(t, p, "Codex: 已經有同名但內容不同的項目")
	if done != 0 {
		t.Fatal("a partial failure left the panel")
	}

	// Trying again repeats only the agent that failed.
	refuse = false
	click(t, p, "建立")
	wait(t, p, "the retry", func() bool { return done == 1 })
	if a, b := len(rec.sent("POST", "agents/claude/skills")), len(rec.sent("POST", "agents/codex/skills")); a != 1 || b != 2 {
		t.Errorf("claude got %d requests and codex %d, want 1 and 2", a, b)
	}
}

// Unticking one of two that share a folder still gave it the skill.
func TestThoseThatShareAreUntickedTogether(t *testing.T) {
	done := 0
	p, rec := open(t, stub.Options{}, func(e *page.Env) {
		skillimport.CreatePanel(e, skillimport.CreateOptions{OnDone: func() { done++ }})
	}, nil)
	fill(t, p, "技能名稱", "notes")
	fill(t, p, "描述", "d")
	fill(t, p, "內容", "c")
	click(t, p, "OpenCode")
	click(t, p, "建立")
	wait(t, p, "the answers", func() bool { return done == 1 })
	if a, b, c := len(rec.sent("POST", "agents/claude/skills")), len(rec.sent("POST", "agents/gemini/skills")), len(rec.sent("POST", "agents/opencode/skills")); a != 1 || b != 0 || c != 0 {
		t.Errorf("claude, gemini, opencode got %d, %d, %d requests", a, b, c)
	}
}

func TestImportFolderPanel(t *testing.T) {
	done := 0
	var chosen string
	var fail error
	p, rec := open(t, stub.Options{}, func(e *page.Env) {
		skillimport.ImportFolderPanel(e, skillimport.FolderOptions{
			ProjectPath: "/Users/demo/app", OnDone: func() { done++ },
			Pick: func(bool) (string, error) { return chosen, fail },
		})
	}, nil)

	click(t, p, "匯入")
	shows(t, p, "請先選擇檔案或資料夾。")

	fail = errString("no dialog service")
	click(t, p, "資料夾")
	wait(t, p, "the picker's error", func() bool { return p.HasText("no dialog service") })

	chosen, fail = "/Users/demo/下載/我的技能.skill", nil
	click(t, p, "檔案")
	wait(t, p, "the path", func() bool { return p.HasText(chosen) })
	click(t, p, "匯入")
	wait(t, p, "the import", func() bool { return done == 1 })
	sent := rec.sent("POST", "agents/claude/skills/import")
	if len(sent) != 1 || sent[0].query != "project_root=%2FUsers%2Fdemo%2Fapp&scope=project" {
		t.Fatalf("sent %+v", sent)
	}
	same(t, body(sent[0]), `{"path":"/Users/demo/下載/我的技能.skill"}`)
}

type errString string

func (e errString) Error() string { return string(e) }
