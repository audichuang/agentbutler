package page

import (
	"path/filepath"
	"testing"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/i18n"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/store"
)

func TestInstallFailurePrecedenceAndCopy(t *testing.T) {
	t.Parallel()
	prefs := store.Open(filepath.Join(t.TempDir(), "store.json"))
	e := NewEnv(i18n.Load("zh-Hant"), api.New("http://127.0.0.1:1/api/v1"), prefs)
	const gh = "github/anthropics/skills"

	for _, tc := range []struct {
		name        string
		code, raw   string
		source      string
		wantShown   string
		wantDetails string
	}{
		{
			name:        "why code wins over text match",
			code:        "RESOURCE_NOT_FOUND",
			raw:         "repository not found",
			source:      gh,
			wantShown:   e.T.T("resourceGone"),
			wantDetails: "repository not found",
		},
		{
			name:        "why code resource exists wins over permission text",
			code:        "RESOURCE_EXISTS",
			raw:         "permission denied",
			source:      gh,
			wantShown:   e.T.T("resourceExists"),
			wantDetails: "permission denied",
		},
		{
			name:        "why code timeout wins over network timed out text",
			code:        api.CodeTimeout,
			raw:         "Request timed out: POST http://127.0.0.1:8899/api/v1/skills/install",
			source:      gh,
			wantShown:   e.T.T("requestTimedOut"),
			wantDetails: "Request timed out: POST http://127.0.0.1:8899/api/v1/skills/install",
		},
		{
			name:        "why code mutation lock busy wins over timed out text",
			code:        "SKILL_MUTATION_LOCK_BUSY",
			raw:         "another aghub mutation is still in progress, so 'install' timed out waiting for the skill mutation lock; retry once it finishes",
			source:      gh,
			wantShown:   e.T.T("mutationBusy"),
			wantDetails: "another aghub mutation is still in progress, so 'install' timed out waiting for the skill mutation lock; retry once it finishes",
		},
		{
			name:        "mutation lock timeout without code says mutationBusy",
			code:        "",
			raw:         "another aghub mutation is still in progress, so 'install' timed out waiting for the skill mutation lock; retry once it finishes",
			source:      gh,
			wantShown:   e.T.T("mutationBusy"),
			wantDetails: "another aghub mutation is still in progress, so 'install' timed out waiting for the skill mutation lock; retry once it finishes",
		},
		{
			name:        "local api network error stays raw",
			code:        "",
			raw:         "Request failed due to a network error: POST http://127.0.0.1:8899/api/v1/skills/install",
			source:      gh,
			wantShown:   "Request failed due to a network error: POST http://127.0.0.1:8899/api/v1/skills/install",
			wantDetails: "",
		},
		{
			name:        "clone failed lets specific text win",
			code:        "CLONE_FAILED",
			raw:         "Failed to access repository: authentication required",
			source:      gh,
			wantShown:   e.T.T("installErrorAuthGitHub"),
			wantDetails: "Failed to access repository: authentication required",
		},
		{
			name:        "clone failed without specific text uses cloneFailed",
			code:        "CLONE_FAILED",
			raw:         "Failed to access repository",
			source:      gh,
			wantShown:   e.T.T("cloneFailed"),
			wantDetails: "Failed to access repository",
		},
		{
			name:        "refusal keeps WordRefusals text without details",
			code:        logic.CodeAuditBlocked,
			raw:         e.T.T("guardBlockedLine"),
			source:      gh,
			wantShown:   e.T.T("guardBlockedLine"),
			wantDetails: "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shown, details := installFailure(e, tc.code, tc.raw, tc.source)
			if shown != tc.wantShown || details != tc.wantDetails {
				t.Errorf("installFailure(%q, %q, %q) = (%q, %q), want (%q, %q)", tc.code, tc.raw, tc.source, shown, details, tc.wantShown, tc.wantDetails)
			}
		})
	}

	if got, want := e.T.T("installErrorAuthGitHub"), "讀不到這個 GitHub 來源：可能需要登入、沒有權限，或來源已不存在。"; got != want {
		t.Errorf("installErrorAuthGitHub = %q, want %q", got, want)
	}
	if got, want := e.T.T("installErrorAuth"), "讀不到這個來源：可能需要登入、沒有權限，或來源已不存在。"; got != want {
		t.Errorf("installErrorAuth = %q, want %q", got, want)
	}
}
