package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/testhome"
)

func TestCodexPluginRoutes(t *testing.T) {
	s, _ := testServer(t, nil)
	w := testhome.NewCodexWorld(t, testhome.CodexWorld{
		Markets: map[string]*testhome.CodexMarket{
			"acme":                  {Kind: "git", Source: "https://github.com/acme/market.git", Plugins: map[string]string{"demo": "1.0.0", "more": "1"}},
			"openai-bundled":        {Kind: "local", Source: "/x", Plugins: map[string]string{"browser": "9"}},
			"openai-curated-remote": {Kind: "remote", Plugins: map[string]string{"asana": "1"}},
		},
		Installed: map[string]*testhome.CodexPlugin{"demo@acme": {Version: "1.0.0", Enabled: true}, "browser@openai-bundled": {Version: "9", Enabled: true}},
	})
	check := func(method, path, body string, status int, wants ...string) string {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1/api/v1/codex-plugins"+path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		out := httptest.NewRecorder()
		s.ServeHTTP(out, r)
		got := out.Body.String()
		if out.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, out.Code, got)
		}
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s %s: %q missing in %s", method, path, want, got)
			}
		}
		return got
	}
	check("GET", "", "", 200, `"id":"demo@acme"`, `"label":"acme/market","url":"https://github.com/acme/market","is_github":true,"can_reinstall":true`,
		`"built_in":true`, `"scope":"global"`)
	check("GET", "/cli/status", "", 200, `"version":"codex-cli 0.180.0"`)
	check("GET", "/detail?plugin_id=demo@acme", "", 200, `"provided_skills":[]`)
	check("POST", "/disable?plugin_id=demo@acme", "", 200, `"enabled":false`)
	check("POST", "/install", `{"plugin_id":"more@acme","scope":"global"}`, 200, "version: 1")
	check("POST", "/install", `{"plugin_id":"none@acme"}`, 400, "PLUGIN_INSTALL_FAILED")
	check("POST", "/update", `{"plugin_id":"demo@acme","scope":"global"}`, 200, `"restart_required":false`)
	check("POST", "/uninstall", `{"plugin_id":"browser@openai-bundled"}`, http.StatusConflict, "CODEX_PLUGIN_BUILT_IN")
	check("DELETE", "/marketplaces/acme", "", http.StatusConflict, "CODEX_MARKETPLACE_IN_USE", "demo, more")
	check("POST", "/uninstall", `{"plugin_id":"more@acme"}`, 200)
	check("GET", "/marketplaces", "", 200, `"kind":"github","repo":"acme/market"`, `"kind":"local","path":"/x"`)
	check("POST", "/marketplaces", `{"source":"owner/fresh","scope":"global","sparse":[]}`, 200, `"name":"fresh"`)
	check("POST", "/marketplaces/fresh/update", "", 200)
	market := check("GET", "-market", "", 200, `"installed_scopes":["global"],"enabled":false`)
	if a, b := strings.Index(market, "more@acme"), strings.Index(market, "asana@"); a < 0 || b < a {
		t.Errorf("the user's marketplaces come before OpenAI's: %s", market)
	}
	if p := w.Read().Installed; len(p) != 2 || p["demo@acme"].Enabled {
		t.Errorf("%v", p)
	}
}
