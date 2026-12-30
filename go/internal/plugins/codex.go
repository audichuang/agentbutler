package plugins

// Codex's plugins, through its own CLI (Go only). "codex plugin" lists, installs
// and removes. It has no command to turn a plugin off: that goes through
// "codex app-server", as Codex's own /plugins screen does, so Codex decides which
// config.toml is meant and how it is written.

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/audichuang/agentbutler/go/internal/git"
	"github.com/audichuang/agentbutler/go/internal/output"
	"github.com/audichuang/agentbutler/go/internal/paths"
)

// codexManifests are where Codex looks for a plugin's manifest.
var codexManifests = []string{".codex-plugin/plugin.json", ".claude-plugin/plugin.json", "plugin.json"}

// codexWrites keeps our own changes apart: two codex processes would both
// rewrite config.toml.
var codexWrites sync.Mutex

// Codex runs the "codex" binary.
type Codex struct{ cli *CLI }

// NewCodex finds codex on PATH or in the usual install locations.
func NewCodex(log output.Log) (*Codex, error) {
	if path := findTool("codex"); path != "" {
		return &Codex{&CLI{tool: "codex", Binary: path, Log: log}}, nil
	}
	return nil, errors.New("codex CLI not found in PATH or common install locations. " +
		"Install Codex: https://developers.openai.com/codex/cli")
}

// Refusal is a change to Codex's plugins that was not made. Text is for users.
type Refusal struct{ Code, Text string }

func (r *Refusal) Error() string { return r.Text }

// CodexPlugin is a plugin of a marketplace Codex knows.
type CodexPlugin struct {
	ID          ID
	Version     string
	Description string // "" where only OpenAI's servers know it
	Installed   bool
	Enabled     bool
	// BuiltIn: comes with Codex or the account, which would bring it back.
	BuiltIn bool
	// Blocked: the marketplace does not let it be installed.
	Blocked bool
	// Repository is the git source of its marketplace, "" for none.
	Repository string
	// Remote: from OpenAI's catalog, which Codex keeps up to date itself.
	Remote bool

	folder string // the plugin in its marketplace, "" when it is elsewhere
}

// Updatable reports that Update has something to do.
func (p CodexPlugin) Updatable() bool { return !p.BuiltIn && !p.Remote }

// codexOwn are the marketplaces Codex itself sets up and keeps.
func codexOwn(marketplace string) bool {
	return slices.Contains([]string{"openai-bundled", "openai-bundled-alpha", "openai-primary-runtime"}, marketplace)
}

func (c *Codex) json(out any, args ...string) error {
	text, err := c.cli.spawn(args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(text, out); err != nil {
		return wrap(err, "failed to parse the output of codex %s", strings.Join(args, " "))
	}
	return nil
}

// Version is "codex --version".
func (c *Codex) Version() (string, error) { return c.cli.Version() }

// Installed lists the installed plugins and returns Codex's folder. "codex plugin
// list" would first download OpenAI's whole catalog, minutes of it, whenever its
// copy is over three hours old.
func (c *Codex) Installed() (list []CodexPlugin, home string, err error) {
	var answer struct {
		Marketplaces []struct {
			Name    string
			Plugins []struct {
				ID, Version, LocalVersion, InstallPolicy string
				Installed, Enabled                       bool
				Source                                   struct{ Type, Path string }
			}
		}
		MarketplaceLoadErrors []struct{ MarketplacePath, Message string }
	}
	if home, err = c.ask("plugin/installed", map[string]any{}, &answer); err != nil {
		return nil, "", err
	}
	for _, e := range answer.MarketplaceLoadErrors {
		c.cli.Log.Warnf("Codex cannot read marketplace %s: %s", e.MarketplacePath, e.Message)
	}
	markets, err := c.markets()
	if err != nil {
		return nil, "", err
	}
	repositories := map[string]string{}
	for _, m := range markets {
		if m.MarketplaceSource.SourceType == "git" {
			repositories[m.Name] = m.MarketplaceSource.Source
		}
	}
	for _, m := range answer.Marketplaces {
		for _, e := range m.Plugins {
			remote := e.Source.Type == "remote"
			// "codex plugin" neither lists nor removes what is shared between accounts.
			if !e.Installed || remote && m.Name != "openai-curated-remote" {
				continue
			}
			id, err := ParseID(e.ID)
			if err != nil {
				c.cli.Log.Warnf("Skipping a Codex plugin: %s", err)
				continue
			}
			p := CodexPlugin{
				ID: id, Version: cmp.Or(e.LocalVersion, e.Version), Installed: true, Enabled: e.Enabled,
				BuiltIn: codexBuiltIn(id, e.InstallPolicy), Remote: remote, Repository: repositories[m.Name],
			}
			if e.Source.Type == "local" {
				p.folder = e.Source.Path
			}
			list = append(list, p)
		}
	}
	return list, home, nil
}

func codexBuiltIn(id ID, policy string) bool {
	return codexOwn(id.Source) || policy == "INSTALLED_BY_DEFAULT"
}

// List is "codex plugin list": the installed plugins and, with "--available",
// the others. Without "--marketplace" it may take minutes, see Installed.
func (c *Codex) List(options ...string) ([]CodexPlugin, error) {
	type entry struct {
		PluginID, Version, InstallPolicy string
		Installed, Enabled               bool
		Source                           struct{ Source, Path string }
		MarketplaceSource                struct{ SourceType, Source string }
	}
	var answer struct{ Installed, Available []entry }
	if err := c.json(&answer, append([]string{"plugin", "list", "--json"}, options...)...); err != nil {
		return nil, err
	}
	var out []CodexPlugin
	for _, e := range append(answer.Installed, answer.Available...) {
		id, err := ParseID(e.PluginID)
		if err != nil {
			c.cli.Log.Warnf("Skipping a Codex plugin: %s", err)
			continue
		}
		p := CodexPlugin{
			ID: id, Version: e.Version, Installed: e.Installed, Enabled: e.Enabled,
			BuiltIn: codexBuiltIn(id, e.InstallPolicy),
			Blocked: e.InstallPolicy == "NOT_AVAILABLE", Remote: e.Source.Source == "remote",
		}
		if e.Source.Source == "local" {
			p.folder = e.Source.Path
		}
		if e.MarketplaceSource.SourceType == "git" {
			p.Repository = e.MarketplaceSource.Source
		}
		if p.folder != "" && !p.Installed {
			if m, err := manifestAt(firstManifest(p.folder, codexManifests)); err == nil && m != nil {
				p.Description = m.Description
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// Info is p as the plugin views read it, home being Codex's folder.
func (p CodexPlugin) Info(home string) *Info {
	folder := paths.Join(home, strings.Join([]string{"plugins/cache", p.ID.Source, p.ID.Name, p.Version}, "/"))
	if p.Version == "" || !paths.IsDir(folder) {
		folder = p.folder
	}
	info := &Info{
		ID: p.ID, DisplayName: p.ID.Name, Version: p.Version, Source: Source{Kind: Local, Value: p.ID.Source},
		InstallPath: folder, Enabled: p.Enabled, manifests: codexManifests,
		Scopes: []ScopeInfo{{Scope: "global", InstallPath: folder, Version: p.Version}},
	}
	if m, err := info.ReadManifest(); err == nil && m != nil {
		info.Description, info.Repository, info.License = &m.Description, m.Repository, m.License
		info.Keywords = m.Keywords
		if !m.Author.IsEmpty() {
			info.Author = &m.Author
		}
	}
	return info
}

// Get returns the installed plugin id.
func (c *Codex) Get(id ID) (CodexPlugin, error) {
	list, _, err := c.Installed()
	if err != nil {
		return CodexPlugin{}, err
	}
	if i := slices.IndexFunc(list, func(p CodexPlugin) bool { return p.ID == id }); i >= 0 {
		return list[i], nil
	}
	return CodexPlugin{}, &Refusal{"CODEX_PLUGIN_NOT_INSTALLED", "Plugin '" + id.String() + "' is not installed in Codex"}
}

func (c *Codex) add(id ID) (version string, err error) {
	var answer struct{ Version string }
	err = c.json(&answer, "plugin", "add", "--json", "--", id.String())
	return answer.Version, err
}

// Install installs id, enabled, and returns its version.
func (c *Codex) Install(id ID) (string, error) {
	codexWrites.Lock()
	defer codexWrites.Unlock()
	return c.add(id)
}

// Uninstall removes id.
func (c *Codex) Uninstall(id ID) error {
	codexWrites.Lock()
	defer codexWrites.Unlock()
	// codex answers that it removed a plugin it never had.
	p, err := c.Get(id)
	if err != nil {
		return err
	}
	if p.BuiltIn {
		return &Refusal{"CODEX_PLUGIN_BUILT_IN", "Plugin '" + id.String() + "' comes with Codex, which would install it again. Disable it instead"}
	}
	return c.cli.run("plugin", "remove", "--", id.String())
}

// Update brings id to the newest version of its marketplace and returns the
// versions from before and after.
func (c *Codex) Update(id ID) (before, after string, err error) {
	codexWrites.Lock()
	defer codexWrites.Unlock()
	p, err := c.Get(id)
	if err != nil {
		return "", "", err
	}
	if !p.Updatable() {
		return "", "", &Refusal{"CODEX_PLUGIN_SELF_UPDATING", "Codex updates plugin '" + id.String() + "' itself"}
	}
	if p.Repository != "" {
		if err := c.upgrade(id.Source); err != nil {
			return "", "", err
		}
	}
	// The upgrade reinstalls only when the marketplace changed, and a plugin may
	// come from a repository of its own.
	if after, err = c.add(id); err != nil {
		return "", "", err
	}
	if !p.Enabled { // add turned it on
		if err := c.setEnabled(id, false); err != nil {
			return "", "", wrap(err, "updated '%s', but it could not be disabled again", id)
		}
	}
	return p.Version, after, nil
}

// SetEnabled turns id on or off and returns it as Codex then has it.
func (c *Codex) SetEnabled(id ID, on bool) (CodexPlugin, error) {
	codexWrites.Lock()
	defer codexWrites.Unlock()
	if _, err := c.Get(id); err != nil {
		return CodexPlugin{}, err
	}
	if err := c.setEnabled(id, on); err != nil {
		return CodexPlugin{}, err
	}
	p, err := c.Get(id)
	if err == nil && p.Enabled != on {
		err = &Refusal{"CODEX_CONFIG_OVERRIDDEN", "Another Codex setting, such as one your organization manages, decides whether '" + id.String() + "' is on"}
	}
	return p, err
}

func (c *Codex) setEnabled(id ID, on bool) error {
	_, err := c.ask("config/value/write", map[string]any{
		"keyPath": "plugins.\"" + id.String() + "\".enabled", "value": on, "mergeStrategy": "upsert",
	}, nil)
	return err
}

// Home is Codex's own folder, which a wrapper of codex may have moved.
func (c *Codex) Home() (string, error) { return c.ask("", nil, nil) }

// ask starts "codex app-server", sends it one request, none when method is "",
// and returns Codex's folder once it is answered, the answer being in out unless
// that is nil.
func (c *Codex) ask(method string, params, out any) (home string, err error) {
	// Codex itself waits 30 s for OpenAI's servers before it lists without them.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.cli.Binary, "app-server")
	cmd.Env = append(os.Environ(), git.GitProxyEnv()...)
	cmd.WaitDelay = time.Second
	git.HideWindow(cmd)
	git.KillDescendants(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", wrap(osError(err), "failed to spawn codex app-server")
	}
	defer func() {
		in.Close() // which ends it
		stop := time.AfterFunc(5*time.Second, cancel)
		defer stop.Stop()
		io.Copy(io.Discard, stdout)
		cmd.Wait()
	}()

	type message map[string]any
	send := []message{
		{"id": 1, "method": "initialize", "params": message{"clientInfo": message{"name": "agentbutler", "version": "1"}}},
		{"method": "initialized"},
	}
	last := 1
	if method != "" {
		send, last = append(send, message{"id": 2, "method": method, "params": params}), 2
	}
	lines := json.NewEncoder(in)
	for _, m := range send {
		if err := lines.Encode(m); err != nil {
			break // it ended; what it answered or printed says why
		}
	}
	answers := bufio.NewReader(stdout)
	for {
		line, readErr := answers.ReadBytes('\n')
		var answer struct {
			ID     any
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if len(line) > 0 && json.Unmarshal(line, &answer) == nil {
			if answer.Error != nil {
				return "", fmt.Errorf("codex app-server: %s", answer.Error.Message)
			}
			if answer.ID == 1.0 {
				var hello struct{ CodexHome string }
				if err := json.Unmarshal(answer.Result, &hello); err != nil {
					return "", wrap(err, "failed to parse the answer of codex app-server")
				}
				home = hello.CodexHome
			}
			if answer.ID == float64(last) {
				if home == "" {
					return "", errors.New("codex app-server does not say where Codex keeps its files; update Codex")
				}
				if out != nil {
					if err := json.Unmarshal(answer.Result, out); err != nil {
						return "", wrap(err, "failed to parse the answer of codex app-server")
					}
				}
				return home, nil
			}
		}
		if readErr != nil {
			if ctx.Err() != nil {
				return "", errors.New("codex app-server timed out")
			}
			return "", fmt.Errorf("codex app-server ended without an answer: %s", strings.TrimSpace(Lossy(stderr.String())))
		}
	}
}

type codexMarketplace struct {
	Name, Root        string
	MarketplaceSource struct{ SourceType, Source string }
}

func (c *Codex) markets() ([]codexMarketplace, error) {
	var answer struct{ Marketplaces []codexMarketplace }
	err := c.json(&answer, "plugin", "marketplace", "list", "--json")
	return answer.Marketplaces, err
}

// Marketplaces lists the marketplaces Codex knows.
func (c *Codex) Marketplaces() ([]Marketplace, error) {
	markets, err := c.markets()
	if err != nil {
		return nil, err
	}
	var out []Marketplace
	for _, m := range markets {
		out = append(out, Marketplace{Name: m.Name, InstallLocation: m.Root, Source: codexSource(m.MarketplaceSource.SourceType, m.MarketplaceSource.Source)})
	}
	return out, nil
}

func codexSource(kind, source string) MarketplaceRef {
	if kind == "local" {
		return MarketplaceRef{Kind: "directory", Value: source}
	}
	if repo, ok := strings.CutPrefix(source, "https://github.com/"); ok {
		return MarketplaceRef{Kind: "github", Value: strings.TrimSuffix(strings.TrimRight(repo, "/"), ".git")}
	}
	return MarketplaceRef{Kind: "git", Value: source}
}

// AddMarketplace adds source: owner/repo, a git URL or a folder.
func (c *Codex) AddMarketplace(source string) (Marketplace, error) {
	codexWrites.Lock()
	defer codexWrites.Unlock()
	var added struct{ MarketplaceName string }
	if err := c.json(&added, "plugin", "marketplace", "add", "--json", "--", source); err != nil {
		return Marketplace{}, err
	}
	list, err := c.Marketplaces()
	if err != nil {
		return Marketplace{}, err
	}
	if i := slices.IndexFunc(list, func(m Marketplace) bool { return m.Name == added.MarketplaceName }); i >= 0 {
		return list[i], nil
	}
	return Marketplace{}, fmt.Errorf("codex added marketplace '%s' but does not list it", added.MarketplaceName)
}

// RemoveMarketplace removes a marketplace without installed plugins. codex would
// leave those behind: still in config.toml and on disk, but in no list.
func (c *Codex) RemoveMarketplace(name string) error {
	codexWrites.Lock()
	defer codexWrites.Unlock()
	// This way codex fails for a marketplace it cannot read.
	installed, err := c.List("--marketplace=" + name)
	if err != nil {
		return err
	}
	var used []string
	for _, p := range installed {
		if p.ID.Source == name {
			used = append(used, p.ID.Name)
		}
	}
	if len(used) > 0 {
		return &Refusal{"CODEX_MARKETPLACE_IN_USE", "Uninstall the plugins of '" + name + "' first: " + strings.Join(used, ", ")}
	}
	return c.cli.run("plugin", "marketplace", "remove", "--", name)
}

// UpdateMarketplace fetches a git marketplace. codex then reinstalls its
// installed plugins, the disabled ones staying disabled.
func (c *Codex) UpdateMarketplace(name string) error {
	codexWrites.Lock()
	defer codexWrites.Unlock()
	return c.upgrade(name)
}

func (c *Codex) upgrade(name string) error {
	return c.cli.run("plugin", "marketplace", "upgrade", "--", name)
}
