package testhome

// A codex that keeps plugins the way codex-cli 0.180.0 does (each case below was
// seen from the real one): add enables what was disabled, remove succeeds for
// what is not there, removing a marketplace leaves its plugins behind in
// config.toml, and upgrade refreshes installed plugins without enabling them.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const fakeCodex = "AGHUB_TEST_FAKE_CODEX"

// CodexMarket is a marketplace of CodexWorld. Plugins maps a name to the version
// it has; Next, when set, is what an upgrade finds.
type CodexMarket struct {
	Kind, Source  string
	Plugins, Next map[string]string
}

// CodexPlugin is one installed plugin of CodexWorld.
type CodexPlugin struct {
	Version string
	Enabled bool
}

// CodexWorld is what the fake codex knows.
type CodexWorld struct {
	Markets   map[string]*CodexMarket
	Installed map[string]*CodexPlugin
	// Managed: another config layer wins over what is written.
	Managed bool
	Calls   []string

	home string
}

// NewCodexWorld puts a codex first on PATH that starts as w.
func NewCodexWorld(t *testing.T, w CodexWorld) *CodexWorld {
	t.Helper()
	installSelf(t, "codex")
	w.home = t.TempDir()
	t.Setenv(fakeCodex, w.home)
	w.save()
	return w.Read()
}

// Home is the folder codex says it keeps its files in.
func (w *CodexWorld) Home() string { return w.home }

// Read is the world as codex left it.
func (w *CodexWorld) Read() *CodexWorld {
	data, err := os.ReadFile(filepath.Join(w.home, "world.json"))
	if err != nil {
		panic(err)
	}
	now := &CodexWorld{home: w.home}
	if err := json.Unmarshal(data, now); err != nil {
		panic(err)
	}
	if now.Installed == nil {
		now.Installed = map[string]*CodexPlugin{}
	}
	return now
}

func (w *CodexWorld) save() {
	data, err := json.Marshal(w)
	if err == nil {
		err = os.WriteFile(filepath.Join(w.home, "world.json"), data, 0o644)
	}
	if err != nil {
		panic(err)
	}
}

func actAsCodex() {
	home, ok := os.LookupEnv(fakeCodex)
	if !ok || !strings.HasPrefix(filepath.Base(os.Args[0]), "codex") {
		return
	}
	w := (&CodexWorld{home: home}).Read()
	if err := w.act(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

func (w *CodexWorld) act(args []string) error {
	line := strings.Join(args, " ")
	w.Calls = append(w.Calls, line)
	w.save()
	last := args[len(args)-1]
	name, market, _ := strings.Cut(last, "@")
	say := func(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }
	is := func(prefix string) bool { return strings.HasPrefix(line, prefix) }
	switch {
	case line == "--version":
		fmt.Println("codex-cli 0.180.0")
	case is("plugin list"):
		_, only, _ := strings.Cut(line, "--marketplace=")
		return say(w.list(is("plugin list --json --available"), only))
	case is("plugin add"):
		m := w.Markets[market]
		if m == nil || m.Plugins[name] == "" {
			return fmt.Errorf("plugin `%s` was not found in marketplace `%s`", name, market)
		}
		w.Installed[last] = &CodexPlugin{m.Plugins[name], true}
		w.save()
		return say(map[string]any{"pluginId": last, "version": m.Plugins[name]})
	case is("plugin remove"):
		delete(w.Installed, last)
		w.save()
	case is("plugin marketplace list"):
		out := []any{}
		for _, name := range slices.Sorted(maps.Keys(w.Markets)) {
			m := w.Markets[name]
			out = append(out, map[string]any{"name": name, "root": filepath.Join(w.home, "markets", name),
				"marketplaceSource": map[string]string{"sourceType": m.Kind, "source": m.Source}})
		}
		return say(map[string]any{"marketplaces": out})
	case is("plugin marketplace add"):
		w.Markets[filepath.Base(last)] = &CodexMarket{Kind: "git", Source: "https://github.com/" + last + ".git"}
		w.save()
		return say(map[string]any{"marketplaceName": filepath.Base(last)})
	case is("plugin marketplace remove"):
		if w.Markets[last] == nil {
			return fmt.Errorf("marketplace `%s` is not configured or installed", last)
		}
		delete(w.Markets, last)
		w.save()
	case is("plugin marketplace upgrade"):
		m := w.Markets[last]
		if m == nil || m.Kind != "git" {
			return fmt.Errorf("marketplace `%s` is not configured as a Git marketplace", last)
		}
		if m.Next != nil {
			m.Plugins, m.Next = m.Next, nil
			for id, p := range w.Installed {
				if name, from, _ := strings.Cut(id, "@"); from == last {
					p.Version = m.Plugins[name]
				}
			}
		}
		w.save()
	case line == "app-server":
		return w.serve()
	default:
		return fmt.Errorf("unrecognized subcommand '%s'", line)
	}
	return nil
}

func (w *CodexWorld) list(available bool, only string) any {
	installed, others := []any{}, []any{}
	for _, market := range slices.Sorted(maps.Keys(w.Markets)) {
		m := w.Markets[market]
		if only != "" && market != only {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(m.Plugins)) {
			id := name + "@" + market
			e := map[string]any{"pluginId": id, "version": m.Plugins[name], "installed": false, "enabled": false, "installPolicy": "AVAILABLE"}
			if m.Kind == "remote" {
				e["source"] = map[string]string{"source": "remote", "id": "plugin_" + name}
			} else {
				e["source"] = map[string]string{"source": "local", "path": filepath.Join(w.home, "markets", market, name)}
				e["marketplaceSource"] = map[string]string{"sourceType": m.Kind, "source": m.Source}
			}
			if p := w.Installed[id]; p != nil {
				e["version"], e["installed"], e["enabled"] = p.Version, true, p.Enabled
				installed = append(installed, e)
			} else if available {
				others = append(others, e)
			}
		}
	}
	return map[string]any{"installed": installed, "available": others}
}

func (w *CodexWorld) serve() error {
	out := json.NewEncoder(os.Stdout)
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		var m struct {
			ID     int
			Method string
			Params struct {
				KeyPath string
				Value   bool
			}
		}
		if err := json.Unmarshal(in.Bytes(), &m); err != nil {
			return err
		}
		switch m.Method {
		case "initialize":
			out.Encode(map[string]any{"id": m.ID, "result": map[string]string{"codexHome": w.home}})
			out.Encode(map[string]any{"method": "remoteControl/status/changed", "params": map[string]string{}})
		case "plugin/installed":
			w.Calls = append(w.Calls, m.Method)
			w.save()
			markets := []any{}
			for _, market := range slices.Sorted(maps.Keys(w.Markets)) {
				list := []any{}
				for _, name := range slices.Sorted(maps.Keys(w.Markets[market].Plugins)) {
					id := name + "@" + market
					p := w.Installed[id]
					if p == nil {
						continue
					}
					e := map[string]any{"id": id, "version": nil, "localVersion": p.Version, "installed": true, "enabled": p.Enabled, "installPolicy": "AVAILABLE",
						"source": map[string]string{"type": "local", "path": filepath.Join(w.home, "markets", market, name)}}
					if w.Markets[market].Kind == "remote" {
						e["version"], e["source"] = p.Version, map[string]string{"type": "remote"}
					}
					list = append(list, e)
				}
				markets = append(markets, map[string]any{"name": market, "plugins": list})
			}
			out.Encode(map[string]any{"id": m.ID, "result": map[string]any{"marketplaces": markets, "marketplaceLoadErrors": []any{}}})
		case "config/value/write":
			id, _ := strings.CutPrefix(m.Params.KeyPath, "plugins.\"")
			id, ok := strings.CutSuffix(id, "\".enabled")
			p := w.Installed[id]
			if !ok || p == nil {
				out.Encode(map[string]any{"id": m.ID, "error": map[string]any{"code": -32600, "message": "Invalid configuration: " + m.Params.KeyPath}})
				continue
			}
			if !w.Managed {
				p.Enabled = m.Params.Value
			}
			w.Calls = append(w.Calls, fmt.Sprintf("%s = %t", m.Params.KeyPath, m.Params.Value))
			w.save()
			out.Encode(map[string]any{"id": m.ID, "result": map[string]string{"status": "ok"}})
		}
	}
	return nil
}
