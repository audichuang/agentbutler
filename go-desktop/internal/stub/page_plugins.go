package stub

// The Claude Code plugins page, written from crates/api/src/dto/plugin.rs.
func init() {
	for pattern, name := range map[string]string{
		"GET plugins":                             "list",
		"GET plugins/detail":                      "detail",
		"GET plugins-market":                      "market",
		"GET plugins/marketplaces":                "marketplaces",
		"POST plugins/enable":                     "enabled",
		"POST plugins/disable":                    "disabled",
		"POST plugins/install":                    "install",
		"POST plugins/uninstall":                  "uninstall",
		"POST plugins/update":                     "update",
		"POST plugins/open-folder":                "nothing",
		"POST plugins/open-skill-in-editor":       "nothing",
		"POST plugins/marketplaces":               "marketplace-add",
		"DELETE plugins/marketplaces/{name}":      "marketplace-mutation",
		"POST plugins/marketplaces/{name}/update": "marketplace-mutation",
	} {
		serve(pattern, "plugins/"+name)
	}
	// Codex's, in the shapes go/internal/api/codexplugins.go answers.
	for pattern, name := range map[string]string{
		"GET codex-plugins":                             "codex-list",
		"GET codex-plugins/detail":                      "codex-detail",
		"GET codex-plugins-market":                      "codex-market",
		"GET codex-plugins/marketplaces":                "codex-marketplaces",
		"POST codex-plugins/enable":                     "codex-enabled",
		"POST codex-plugins/disable":                    "codex-disabled",
		"POST codex-plugins/install":                    "install",
		"POST codex-plugins/uninstall":                  "uninstall",
		"POST codex-plugins/update":                     "update",
		"POST codex-plugins/open-folder":                "nothing",
		"POST codex-plugins/open-skill-in-editor":       "nothing",
		"POST codex-plugins/marketplaces":               "marketplace-add",
		"DELETE codex-plugins/marketplaces/{name}":      "marketplace-mutation",
		"POST codex-plugins/marketplaces/{name}/update": "marketplace-mutation",
	} {
		serve(pattern, "plugins/"+name)
	}
}
