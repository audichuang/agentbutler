package plugins

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/output"
	"github.com/audichuang/agentbutler/go/internal/testhome"
)

func codexWorld(t *testing.T) (*Codex, *testhome.CodexWorld) {
	t.Helper()
	w := testhome.NewCodexWorld(t, testhome.CodexWorld{
		Markets: map[string]*testhome.CodexMarket{
			"acme": {Kind: "git", Source: "https://github.com/acme/market.git",
				Plugins: map[string]string{"demo": "1.0.0", "other": "3.0.0"}, Next: map[string]string{"demo": "1.1.0", "other": "3.0.0"}},
			"disk":                  {Kind: "local", Source: "/src", Plugins: map[string]string{"tool": "2.0.0"}},
			"openai-bundled":        {Kind: "local", Source: "/x", Plugins: map[string]string{"browser": "9"}},
			"openai-curated-remote": {Kind: "remote", Plugins: map[string]string{"gmail": "0.1"}},
		},
		Installed: map[string]*testhome.CodexPlugin{
			"demo@acme": {Version: "1.0.0"}, "browser@openai-bundled": {Version: "9", Enabled: true},
			"gmail@openai-curated-remote": {Version: "0.1", Enabled: true},
		},
	})
	c, err := NewCodex(output.Log{})
	if err != nil {
		t.Fatal(err)
	}
	return c, w
}

func refused(t *testing.T, err error, code string) {
	t.Helper()
	var r *Refusal
	if !errors.As(err, &r) || r.Code != code {
		t.Errorf("%v, want %s", err, code)
	}
}

func TestCodexUpdateKeepsADisabledPluginOff(t *testing.T) {
	c, w := codexWorld(t)
	before, after, err := c.Update(ID{"demo", "acme"})
	if err != nil || before != "1.0.0" || after != "1.1.0" {
		t.Fatalf("%s to %s: %v", before, after, err)
	}
	now := w.Read()
	if p := now.Installed["demo@acme"]; p.Enabled || p.Version != "1.1.0" {
		t.Errorf("%+v", p)
	}
	// Without the write the fake has it enabled: the add really turned it on.
	if calls := strings.Join(now.Calls, "\n"); !strings.Contains(calls, "plugin add --json -- demo@acme") ||
		!strings.Contains(calls, `plugins."demo@acme".enabled = false`) {
		t.Error(calls)
	}
}

func TestCodexToggle(t *testing.T) {
	c, w := codexWorld(t)
	p, err := c.SetEnabled(ID{"demo", "acme"}, true)
	if err != nil || !p.Enabled || !w.Read().Installed["demo@acme"].Enabled {
		t.Errorf("%+v %v", p, err)
	}
	_, err = c.SetEnabled(ID{"none", "acme"}, true)
	refused(t, err, "CODEX_PLUGIN_NOT_INSTALLED")
}

func TestCodexToggleThatAnotherLayerUndoes(t *testing.T) {
	w := testhome.NewCodexWorld(t, testhome.CodexWorld{Managed: true,
		Markets:   map[string]*testhome.CodexMarket{"acme": {Kind: "git", Plugins: map[string]string{"demo": "1"}}},
		Installed: map[string]*testhome.CodexPlugin{"demo@acme": {Version: "1", Enabled: true}}})
	c, err := NewCodex(output.Log{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.SetEnabled(ID{"demo", "acme"}, false)
	refused(t, err, "CODEX_CONFIG_OVERRIDDEN")
	if !w.Read().Installed["demo@acme"].Enabled {
		t.Error("the fake did not hold it on")
	}
}

func TestCodexRefusals(t *testing.T) {
	c, w := codexWorld(t)
	refused(t, c.Uninstall(ID{"browser", "openai-bundled"}), "CODEX_PLUGIN_BUILT_IN")
	refused(t, c.Uninstall(ID{"none", "acme"}), "CODEX_PLUGIN_NOT_INSTALLED")
	refused(t, c.RemoveMarketplace("acme"), "CODEX_MARKETPLACE_IN_USE")
	for _, id := range []ID{{"browser", "openai-bundled"}, {"gmail", "openai-curated-remote"}} {
		_, _, err := c.Update(id)
		refused(t, err, "CODEX_PLUGIN_SELF_UPDATING")
	}
	if now := w.Read(); len(now.Installed) != 3 || now.Markets["acme"] == nil {
		t.Errorf("something was removed: %v", now.Calls)
	}
	if err := c.Uninstall(ID{"demo", "acme"}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveMarketplace("acme"); err != nil || w.Read().Markets["acme"] != nil {
		t.Errorf("without plugins it can go: %v", err)
	}
}

func TestCodexInfoReadsTheInstalledCopy(t *testing.T) {
	c, w := codexWorld(t)
	root := filepath.Join(w.Home(), "plugins", "cache", "acme", "demo", "1.0.0")
	writeFile(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"demo","description":"For Codex","skills":"./skills/"}`)
	writeFile(t, filepath.Join(root, ".claude-plugin", "plugin.json"), `{"name":"demo","description":"For Claude"}`)
	writeFile(t, filepath.Join(root, "skills", "hi", "SKILL.md"), "---\nname: hi\ndescription: d\n---\n")
	home, err := c.Home()
	if err != nil || home != w.Home() {
		t.Fatalf("%s %v", home, err)
	}
	p, err := c.Get(ID{"demo", "acme"})
	if err != nil {
		t.Fatal(err)
	}
	info := p.Info(home)
	if info.Description == nil || *info.Description != "For Codex" || !info.HasSkills() || filepath.Clean(info.InstallPath) != root {
		t.Errorf("%+v", info)
	}
}

// Without a marketplace named, "codex plugin list" may download OpenAI's whole
// catalog first, which takes minutes.
func TestCodexInstalledLeavesTheCatalogAlone(t *testing.T) {
	c, w := codexWorld(t)
	list, home, err := c.Installed()
	if err != nil || home != w.Home() || len(list) != 3 {
		t.Fatalf("%+v %s %v", list, home, err)
	}
	for _, p := range list {
		if want := map[string]CodexPlugin{
			"demo@acme":                   {Version: "1.0.0", Repository: "https://github.com/acme/market.git"},
			"browser@openai-bundled":      {Version: "9", Enabled: true, BuiltIn: true},
			"gmail@openai-curated-remote": {Version: "0.1", Enabled: true, Remote: true},
		}[p.ID.String()]; p.Version != want.Version || p.Enabled != want.Enabled || p.BuiltIn != want.BuiltIn || p.Remote != want.Remote || p.Repository != want.Repository {
			t.Errorf("%+v", p)
		}
	}
	if _, err := c.SetEnabled(ID{"demo", "acme"}, true); err != nil {
		t.Error(err)
	}
	if _, _, err := c.Update(ID{"demo", "acme"}); err != nil {
		t.Error(err)
	}
	if err := c.Uninstall(ID{"demo", "acme"}); err != nil {
		t.Error(err)
	}
	if err := c.RemoveMarketplace("acme"); err != nil {
		t.Error(err)
	}
	for _, call := range w.Read().Calls {
		if strings.HasPrefix(call, "plugin list") && !strings.Contains(call, "--marketplace=") {
			t.Error(call)
		}
	}
}
