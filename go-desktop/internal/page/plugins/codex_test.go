package plugins

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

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

// Switching to Codex and back during a batch preserves the batch's state, so
// installing and removing a queued plugin drops it from the old batch too.
func TestTabSwitchDuringBatchDropsUninstalledPlugin(t *testing.T) {
	for _, c := range []struct {
		name, tab, other, listPath, marketPath, installPath string
	}{
		{"claude via codex", "Claude Code", "Codex", "plugins", "plugins-market", "plugins/install"},
		{"codex via claude", "Codex", "Claude Code", "codex-plugins", "codex-plugins-market", "codex-plugins/install"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := open(t, stub.Options{})
			f.set(func() {
				f.answers[c.listPath] = `{"plugins":[]}`
				f.answers[c.marketPath] = threeMarketPlugins()
			})
			f.Env.Queries.PluginsWritten()
			if c.tab == "Codex" {
				f.click("Codex")
			}
			f.until("empty tab", func() bool { return f.says(f.tr("noPluginsInstalled")) })
			f.click(f.tr("installFromMarket"))
			f.see(f.tr("pluginInstallAllCount", "count", 3))

			hold := make(chan struct{})
			f.set(func() { f.hold = hold })
			f.click(f.tr("pluginInstallAllCount", "count", 3))
			f.until("first install", func() bool { return len(f.writes()) == 1 })

			// Switch to the other tab and back while the batch is running.
			f.closeMarket(1)
			f.click(c.other)
			f.click(c.tab)
			f.until("back on tab", func() bool { return f.says(f.tr("noPluginsInstalled")) })
			f.click(f.tr("installFromMarket"))
			f.see("three")
			if btn, ok := f.AccessNamed(f.tr("install") + " one"); !ok || !btn.Disabled {
				t.Fatalf("in-flight install lost across tab switch: ok=%v btn=%+v", ok, btn)
			}

			// Install the last queued plugin by itself, then remove it.
			f.set(func() {
				f.hold = nil
				f.answers[c.listPath] = installedListIn("three", "m")
			})
			f.click(f.tr("install") + " three")
			f.until("trash for three", func() bool {
				_, ok := f.AccessNamed(f.tr("uninstallPlugin") + " three")
				return ok
			})
			f.click(f.tr("uninstallPlugin") + " three")
			f.set(func() { f.answers[c.listPath] = `{"plugins":[]}` })
			f.click(f.tr("uninstall"))
			f.until("three installable again", func() bool {
				btn, ok := f.AccessNamed(f.tr("install") + " three")
				return ok && !btn.Disabled
			})

			// Finish the old batch: two installs, three must not install again.
			close(hold)
			f.see(f.tr("pluginInstalled", "id", "two@m"))
			f.Advance(time.Second)
			time.Sleep(100 * time.Millisecond)
			f.Advance(time.Second)

			wantThree := `POST ` + c.installPath + ` {"plugin_id":"three@m","scope":"global"}`
			n := 0
			for _, line := range f.writes() {
				if line == wantThree {
					n++
				}
			}
			if n != 1 {
				t.Fatalf("three@m installed %d times: %q", n, f.writes())
			}
		})
	}
}

func TestCodexMarketUninstallAllowsReinstall(t *testing.T) {
	f := openCodex(t)
	f.set(func() {
		f.answers["codex-plugins"] = `{"plugins":[]}`
		f.answers["codex-plugins-market"] = threeMarketPlugins()
	})
	f.Env.Queries.PluginsWritten()
	f.until("empty codex list", func() bool { return f.says(f.tr("noPluginsInstalled")) })
	f.click(f.tr("installFromMarket"))
	f.see("one")

	f.set(func() { f.answers["codex-plugins"] = installedListIn("one", "m") })
	f.click(f.tr("install") + " one")
	f.until("installed check", func() bool {
		_, ok := f.AccessNamed(f.tr("installed") + " one")
		return ok
	})
	f.click(f.tr("uninstallPlugin") + " one")
	f.set(func() { f.answers["codex-plugins"] = `{"plugins":[]}` })
	f.click(f.tr("uninstall"))
	f.until("install button back", func() bool {
		btn, ok := f.AccessNamed(f.tr("install") + " one")
		return ok && !btn.Disabled
	})
	sent := len(f.writes())
	f.click(f.tr("install") + " one")
	f.until("reinstalled", func() bool { return len(f.writes()) > sent })
	want := `POST codex-plugins/install {"plugin_id":"one@m","scope":"global"}`
	if got := f.writes()[sent:]; !slices.Equal(got, []string{want}) {
		t.Fatalf("sent %q, want [%q]", got, want)
	}
}
