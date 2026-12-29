package logic

import (
	"fmt"
	"testing"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
)

func TestFilterCodexMarket(t *testing.T) {
	entry := func(name, description string) api.CCPluginMarketResponse {
		return api.CCPluginMarketResponse{ID: name + "@m", Name: name, Description: description}
	}
	all := []api.CCPluginMarketResponse{entry("other", "about git"), entry("my-git", ""), entry("github", ""), entry("Git", ""), entry("none", "")}
	shown, more := FilterCodexMarket(all, " GIT ", []api.CCPluginMarketResponse{entry("Git", ""), entry("gitlab", "")})
	if got := fmt.Sprint(mapped(shown, func(p api.CCPluginMarketResponse) string { return p.Name })); got != "[Git github gitlab my-git other]" || more {
		t.Error(got, more)
	}
	for range codexMarketShown {
		all = append(all, entry("x", ""))
	}
	if shown, more := FilterCodexMarket(all, "", nil); len(shown) != codexMarketShown || !more || shown[0].Name != "other" {
		t.Error(len(shown), more)
	}
}
