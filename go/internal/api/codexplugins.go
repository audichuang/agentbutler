package api

// Codex's plugins (Go only): the shapes of plugins.go, so that the desktop app
// shows both with one page.

import (
	"net/http"
	"slices"
	"strings"

	"github.com/audichuang/agentbutler/go/internal/git"
	"github.com/audichuang/agentbutler/go/internal/plugins"
)

func init() {
	handle("GET /codex-plugins", listCodexPlugins)
	handle("GET /codex-plugins/detail", codexPluginDetail)
	handle("POST /codex-plugins/enable", toggleCodexPlugin(true))
	handle("POST /codex-plugins/disable", toggleCodexPlugin(false))
	handle("POST /codex-plugins/install", installCodexPlugin)
	handle("POST /codex-plugins/uninstall", uninstallCodexPlugin)
	handle("POST /codex-plugins/update", updateCodexPlugin)
	handle("POST /codex-plugins/open-folder", openCodexPluginFolder)
	handle("POST /codex-plugins/open-skill-in-editor", openPluginSkill(func(r *request, id plugins.ID) (*plugins.Info, error) {
		p, home, err := r.codexPlugin(id)
		return p.Info(home), err
	}))
	handle("GET /codex-plugins/cli/status", codexStatus)
	handle("GET /codex-plugins/marketplaces", listCodexMarketplaces)
	handle("POST /codex-plugins/marketplaces", addCodexMarketplace)
	handle("DELETE /codex-plugins/marketplaces/{name}", removeCodexMarketplace)
	handle("POST /codex-plugins/marketplaces/{name}/update", updateCodexMarketplace)
	handle("GET /codex-plugins-market", codexMarket)
}

func (r *request) codex() (*plugins.Codex, error) {
	codex, err := plugins.NewCodex(r.server.log)
	if err != nil {
		return nil, r.pluginFailure(http.StatusInternalServerError, "INTERNAL_ERROR", "codex CLI is not installed or not on PATH", err)
	}
	return codex, nil
}

// codexPlugin is the installed plugin id and Codex's folder.
func (r *request) codexPlugin(id plugins.ID) (plugins.CodexPlugin, string, error) {
	codex, err := r.codex()
	if err != nil {
		return plugins.CodexPlugin{}, "", err
	}
	p, err := codex.Get(id)
	if err != nil {
		return p, "", r.pluginFailure(http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to list Codex plugins", err)
	}
	home, err := codex.Home()
	if err != nil {
		return p, "", r.pluginFailure(http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to find Codex's folder", err)
	}
	return p, home, nil
}

// queryID is the plugin ?plugin_id= names.
func (r *request) queryID() (plugins.ID, error) {
	raw, ok := r.param("plugin_id")
	if !ok {
		return plugins.ID{}, statusError(http.StatusUnprocessableEntity)
	}
	return pluginID(raw)
}

func viewCodexPlugin(p plugins.CodexPlugin, info *plugins.Info) pluginView {
	v := viewPlugin(info, nil)
	v.BuiltIn = p.BuiltIn
	v.SourceInfo = sourceInfoView{Label: p.ID.Source, CanReinstall: p.Updatable()}
	if source, err := git.ResolveRemoteSource(p.Repository); p.Repository != "" && err == nil {
		address := strings.TrimSuffix(strings.TrimRight(source.SourceURL, "/"), ".git")
		v.SourceInfo.Label, v.SourceInfo.URL, v.SourceInfo.IsGitHub = source.Source, &address, source.SourceType == git.SourceGithub
	}
	return v
}

func listCodexPlugins(r *request) (any, error) {
	codex, err := r.codex()
	if err != nil {
		return nil, err
	}
	found, err := codex.List(false)
	if err != nil {
		return nil, r.pluginFailure(http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to list Codex plugins", err)
	}
	home, err := codex.Home()
	if err != nil {
		return nil, r.pluginFailure(http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to find Codex's folder", err)
	}
	out := []pluginView{}
	for _, p := range found {
		out = append(out, viewCodexPlugin(p, p.Info(home)))
	}
	slices.SortStableFunc(out, func(a, b pluginView) int { return strings.Compare(a.Name, b.Name) })
	return struct {
		Plugins []pluginView `json:"plugins"`
	}{out}, nil
}

func codexPluginDetail(r *request) (any, error) {
	id, err := r.queryID()
	if err != nil {
		return nil, err
	}
	p, home, err := r.codexPlugin(id)
	if err != nil {
		return nil, err
	}
	info := p.Info(home)
	return r.detailOf(info, viewCodexPlugin(p, info)), nil
}

func toggleCodexPlugin(on bool) handler {
	return func(r *request) (any, error) {
		id, err := r.queryID()
		if err != nil {
			return nil, err
		}
		codex, err := r.codex()
		if err != nil {
			return nil, err
		}
		p, err := codex.SetEnabled(id, on)
		if err != nil {
			return nil, r.pluginFailure(http.StatusInternalServerError, "PLUGIN_TOGGLE_FAILED", "Codex did not save the change", err)
		}
		home, err := codex.Home()
		if err != nil {
			return nil, r.pluginFailure(http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to find Codex's folder", err)
		}
		return viewCodexPlugin(p, p.Info(home)), nil
	}
}

func (r *request) codexBody() (*plugins.Codex, plugins.ID, error) {
	body, err := r.decode(removeType)
	if err != nil {
		return nil, plugins.ID{}, err
	}
	id, err := pluginID(str(body, "plugin_id"))
	if err != nil {
		return nil, id, err
	}
	codex, err := r.codex()
	return codex, id, err
}

func installCodexPlugin(r *request) (any, error) {
	codex, id, err := r.codexBody()
	if err != nil {
		return nil, err
	}
	version, err := codex.Install(id)
	if err != nil {
		return nil, r.pluginFailure(http.StatusBadRequest, "PLUGIN_INSTALL_FAILED", "Failed to install plugin", err)
	}
	return outcome{true, "Plugin '" + id.String() + "' installed successfully (version: " + version + ")"}, nil
}

func uninstallCodexPlugin(r *request) (any, error) {
	codex, id, err := r.codexBody()
	if err != nil {
		return nil, err
	}
	if err := codex.Uninstall(id); err != nil {
		return nil, r.pluginFailure(http.StatusBadRequest, "PLUGIN_UNINSTALL_FAILED", "Failed to uninstall plugin", err)
	}
	return outcome{true, "Plugin '" + id.String() + "' uninstalled successfully"}, nil
}

func updateCodexPlugin(r *request) (any, error) {
	codex, id, err := r.codexBody()
	if err != nil {
		return nil, err
	}
	before, after, err := codex.Update(id)
	if err != nil {
		return nil, r.pluginFailure(http.StatusBadRequest, "PLUGIN_UPDATE_FAILED", "Failed to update plugin", err)
	}
	return struct {
		outcome
		RestartRequired bool `json:"restart_required"`
	}{outcome{true, "Plugin '" + id.String() + "' updated successfully (version: " + after + ")"}, before != after}, nil
}

func openCodexPluginFolder(r *request) (any, error) {
	id, err := r.queryID()
	if err != nil {
		return nil, err
	}
	p, home, err := r.codexPlugin(id)
	if err != nil {
		return nil, err
	}
	return r.openFolderOf(p.Info(home))
}

func codexStatus(r *request) (any, error) {
	codex, err := plugins.NewCodex(r.server.log)
	if err != nil {
		return toolStatus(nil, err), nil
	}
	return toolStatus(codex.Version, nil), nil
}

func listCodexMarketplaces(r *request) (any, error) {
	codex, err := r.codex()
	if err != nil {
		return nil, err
	}
	entries, err := codex.Marketplaces()
	if err != nil {
		return nil, r.pluginFailure(http.StatusBadGateway, "PLUGIN_MARKETPLACE_LIST_FAILED", "Failed to list marketplaces", err)
	}
	out := []marketplaceView{}
	for _, m := range entries {
		out = append(out, viewMarketplace(m))
	}
	return struct {
		Marketplaces []marketplaceView `json:"marketplaces"`
	}{out}, nil
}

func addCodexMarketplace(r *request) (any, error) {
	body, err := r.decode(marketplaceAddType)
	if err != nil {
		return nil, err
	}
	codex, err := r.codex()
	if err != nil {
		return nil, err
	}
	source := str(body, "source")
	added, err := codex.AddMarketplace(source)
	if err != nil {
		return nil, r.pluginFailure(http.StatusBadRequest, "PLUGIN_MARKETPLACE_ADD_FAILED", "Failed to add marketplace '"+source+"'", err)
	}
	v := viewMarketplace(added)
	return marketplaceOutcome{outcome{true, "Added marketplace '" + added.Name + "'"}, &v}, nil
}

func removeCodexMarketplace(r *request) (any, error) {
	codex, err := r.codex()
	if err != nil {
		return nil, err
	}
	name := r.params["name"]
	if err := codex.RemoveMarketplace(name); err != nil {
		return nil, r.pluginFailure(http.StatusBadRequest, "PLUGIN_MARKETPLACE_REMOVE_FAILED", "Failed to remove marketplace '"+name+"'", err)
	}
	return marketplaceOutcome{outcome: outcome{true, "Removed marketplace '" + name + "'"}}, nil
}

func updateCodexMarketplace(r *request) (any, error) {
	codex, err := r.codex()
	if err != nil {
		return nil, err
	}
	name := r.params["name"]
	if err := codex.UpdateMarketplace(name); err != nil {
		return nil, r.pluginFailure(http.StatusBadGateway, "PLUGIN_MARKETPLACE_UPDATE_FAILED", "Failed to update marketplace '"+name+"'", err)
	}
	return marketplaceOutcome{outcome: outcome{true, "Updated marketplace '" + name + "'"}}, nil
}

// codexMarketPlugin leaves out what Codex does not say: OpenAI's catalog has tens
// of thousands of plugins.
type codexMarketPlugin struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Description     string   `json:"description,omitzero"`
	Version         string   `json:"version,omitzero"`
	Marketplace     string   `json:"marketplace"`
	GitHubURL       string   `json:"github_url,omitzero"`
	Installed       bool     `json:"installed,omitzero"`
	InstalledScopes []string `json:"installed_scopes,omitzero"`
	Enabled         *bool    `json:"enabled,omitempty"`
}

// codexMarket lists what can be installed: the user's own marketplaces, then
// what comes with Codex, then OpenAI's catalog.
func codexMarket(r *request) (any, error) {
	codex, err := r.codex()
	if err != nil {
		return nil, err
	}
	found, err := codex.List(true)
	if err != nil {
		return nil, r.pluginFailure(http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to list Codex plugins", err)
	}
	rank := func(p plugins.CodexPlugin) int {
		switch {
		case p.Remote:
			return 2
		case p.BuiltIn:
			return 1
		}
		return 0
	}
	slices.SortStableFunc(found, func(a, b plugins.CodexPlugin) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return strings.Compare(a.ID.Name, b.ID.Name)
	})
	out := []codexMarketPlugin{}
	for _, p := range found {
		if p.Blocked && !p.Installed {
			continue
		}
		v := codexMarketPlugin{
			ID: p.ID.String(), Name: p.ID.Name, Description: p.Description, Version: p.Version, Marketplace: p.ID.Source, Installed: p.Installed,
		}
		if strings.HasPrefix(p.Repository, "https://github.com/") {
			v.GitHubURL = p.Repository
		}
		if p.Installed {
			v.InstalledScopes, v.Enabled = []string{"global"}, &p.Enabled
		}
		out = append(out, v)
	}
	return out, nil
}
