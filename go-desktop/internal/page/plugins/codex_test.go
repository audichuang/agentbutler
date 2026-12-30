package plugins

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

func openCodex(t *testing.T) fixture {
	t.Helper()
	f := open(t, stub.Options{})
	f.click("Codex")
	f.see("review-kit")
	return f
}

func TestCodexTabActsOnCodexOnly(t *testing.T) {
	f := openCodex(t)
	if f.says("context7") {
		t.Errorf("claude's plugins are still shown: %q", f.Texts())
	}
	if err := f.Click(f.tr("reinstallPlugin")); err == nil {
		t.Error("an update of Codex's reinstalls already")
	}
	f.click(f.tr("disablePlugin"))
	f.sends("POST codex-plugins/disable?plugin_id=review-kit@acme-tools")
	f.click(f.tr("uninstallPlugin"))
	f.click(f.tr("uninstall"))
	f.until("uninstall", func() bool { return len(f.writes()) == 2 })
	if got := f.writes()[1]; !strings.HasPrefix(got, "POST codex-plugins/uninstall ") {
		t.Error(got)
	}
	f.click("Claude Code")
	f.see("context7")
}

func TestCodexBuiltInStays(t *testing.T) {
	f := openCodex(t)
	f.click("browser")
	f.see(f.tr("codexBuiltIn"))
	if err := f.Click(f.tr("uninstallPlugin")); err == nil {
		t.Error("a built-in plugin can be uninstalled")
	}
	f.click(f.tr("multiSelect"))
	f.click("gmail")
	f.click("browser")
	f.click(f.tr("deleteSelected"))
	f.see(f.tr("bulkUninstallPluginsConfirm", "count", 1))
}

// An agentbutler from before Codex's plugins answers 404.
func TestCodexOnAnOldServer(t *testing.T) {
	f := open(t, stub.Options{})
	f.set(func() { f.gone = "codex-plugins" })
	f.click("Codex")
	f.see(f.tr("codexPluginsTooOld"))
	f.click("Claude Code")
	f.see("context7")
}

func TestCodexMarketListsTheFirst(t *testing.T) {
	f := open(t, stub.Options{})
	var all []string
	for i := range 300 {
		all = append(all, fmt.Sprintf(`{"id":"p%03d@m","name":"p%03d","marketplace":"m"}`, i, i))
	}
	f.set(func() { f.answers["codex-plugins-market"] = "[" + strings.Join(all, ",") + "]" })
	f.click("Codex")
	f.see("review-kit")
	f.click(f.tr("installFromMarket"))
	f.see(f.tr("pluginMarketMore", "count", 200))
	if f.says("p200") || f.says(f.tr("pluginInstallAll")) {
		t.Error("it lists or offers more than the first")
	}
}

func TestCodexSources(t *testing.T) {
	f := openCodex(t)
	f.click(f.tr("installFromMarket"))
	f.click(f.tr("pluginMarketTabMarketplaces"))
	f.see("my-plugins")
	for _, none := range []string{f.tr("marketplaceRefresh") + " my-plugins", f.tr("marketplaceRemove") + " openai-bundled"} {
		if err := f.Click(none); err == nil {
			t.Errorf("%q is offered", none)
		}
	}
	f.click(f.tr("marketplaceRefreshAll"))
	f.sends("POST codex-plugins/marketplaces/acme-tools/update")
	f.set(func() {
		f.fails["DELETE codex-plugins/marketplaces/acme-tools"] = "Uninstall the plugins of 'acme-tools' first: review-kit"
		f.code = "CODEX_MARKETPLACE_IN_USE"
	})
	f.until("the end of the refresh", func() bool { return f.Click(f.tr("marketplaceRemove")+" acme-tools") == nil && len(f.writes()) > 1 })
	f.see(f.tr("codexMarketplaceInUse", "names", "review-kit"))
}

// The tabs are over the page: what is under them must still be reached.
func TestTabKeyGoesFromTheTabsIntoThePage(t *testing.T) {
	for name, next := range map[string]string{"list": "searchPlugins", "failed": "retry"} {
		t.Run(name, func(t *testing.T) {
			f := open(t, stub.Options{})
			if name == "failed" {
				f.set(func() { f.fails["GET codex-plugins"] = "no codex" })
			}
			f.click("Codex")
			f.until(next, func() bool { return f.says(f.tr(next)) })
			if err := f.Focus("Codex"); err != nil {
				t.Fatal(err)
			}
			f.Key(0, ui.KeyTab)
			if !f.Focused(f.tr(next)) {
				t.Errorf("Tab went past %q", f.tr(next))
			}
		})
	}
}

func TestCodexMarketSaysWhyItTakesLong(t *testing.T) {
	f := openCodex(t)
	f.set(func() { f.holdReads = "codex-plugins-market" })
	f.click(f.tr("installFromMarket"))
	f.see(f.tr("codexMarketLoading"))
}
