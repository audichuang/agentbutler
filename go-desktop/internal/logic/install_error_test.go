package logic

import (
	"testing"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
)

func TestIsGitHubSource(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   bool
	}{
		{"", false},
		{"github/anthropics/skills", true},
		{"GitHub/anthropics/skills", true},
		{"github:anthropics/skills", true},
		{"anthropics/skills", true},
		{"https://github.com/anthropics/skills", true},
		{"https://GitHub.com:443/anthropics/skills.git", true},
		{"http://github.com/anthropics/skills", true},
		{"ssh://git@github.com/anthropics/skills.git", true},
		{"git@github.com:anthropics/skills.git", true},
		{"https://github.com.evil.test/anthropics/skills", false},
		{"https://gitlab.com/team/skills", false},
		{"git@gitlab.com:team/skills.git", false},
		{"gitlab.example/team/skills", false},
		{"/local/path/skills", false},
		{"./local-skills", false},
		{"~/skills", false},
	} {
		if got := IsGitHubSource(tc.source); got != tc.want {
			t.Errorf("IsGitHubSource(%q) = %v, want %v", tc.source, got, tc.want)
		}
	}
}

func TestInstallErrorKey(t *testing.T) {
	const (
		gh    = "github/anthropics/skills"
		other = "https://git.internal.example/team/skills"
	)
	for _, tc := range []struct {
		name   string
		code   string
		raw    string
		source string
		want   string
	}{
		// Refusals already worded by Env.WordRefusals must never be overwritten.
		{"audit blocked", CodeAuditBlocked, "沒有安裝：發現可疑跡象", gh, ""},
		{"audit blocked with keyword", CodeAuditBlocked, "disk full", gh, ""},
		{"audit failed", CodeAuditFailed, "沒有安裝：無法完成檢查", gh, ""},
		{"locally edited", CodeLocallyEdited, "已保留：你改過這個技能", gh, ""},
		{"content changed", CodeContentChanged, "沒有寫入：詢問之後內容已經改變", gh, ""},

		// Server error codes take precedence over text.
		{"request timeout code github", api.CodeTimeout, "Request timed out: POST http://127.0.0.1:8899/api/v1/skills/install", gh, "requestTimedOut"},
		{"request timeout code mcp", api.CodeTimeout, "Request timed out: POST http://127.0.0.1:8899/api/v1/agents/claude/mcps", "", "requestTimedOut"},
		{"mutation lock busy code", "SKILL_MUTATION_LOCK_BUSY", "another aghub mutation is still in progress, so 'install' timed out waiting for the skill mutation lock; retry once it finishes", gh, "mutationBusy"},
		{"mutation lock timeout without code", "", "another aghub mutation is still in progress, so 'install' timed out waiting for the skill mutation lock; retry once it finishes", gh, "mutationBusy"},
		{"install timeout github", "SKILLS_INSTALL_TIMEOUT", "Skills installation timed out after 5 minutes", gh, "installErrorNetworkGitHub"},
		{"install timeout non-github", "SKILLS_INSTALL_TIMEOUT", "Skills installation timed out after 5 minutes", other, "installErrorNetwork"},
		{"clone auth code github", "CLONE_FAILED", "Failed to access repository: authentication required", "anthropics/skills", "installErrorAuthGitHub"},
		{"clone auth code non-github", "CLONE_FAILED", "Failed to access repository: authentication required", other, "installErrorAuth"},
		{"clone generic code stays unmapped", "CLONE_FAILED", "Failed to access repository", gh, ""},
		{"read-only scope code", "READ_ONLY_SCOPE", "Scope is read-only", "", "installErrorNotWritable"},

		// Network / host does not answer.
		{"could not resolve host github", "", "failed to clone https://github.com/anthropics/skills.git: could not resolve host", gh, "installErrorNetworkGitHub"},
		{"could not resolve host non-github", "", "failed to clone https://git.internal.example/team/skills.git: could not resolve host", other, "installErrorNetwork"},
		{"local server network error mcp stays raw", "", "Request failed due to a network error: POST http://127.0.0.1:8899/api/v1/agents/claude/mcps", "", ""},
		{"local server network error github stays raw", "", "Request failed due to a network error: POST http://127.0.0.1:8899/api/v1/skills/install", gh, ""},
		{"failed to connect", "", "fatal: unable to access 'https://git.internal.example/a/b': Failed to connect to git.internal.example port 443", other, "installErrorNetwork"},
		{"connection failed", "", "Fetch failed: connection failed", gh, "installErrorNetworkGitHub"},
		{"operation timed out", "", "operation timed out", other, "installErrorNetwork"},

		// Needs sign-in / no permission for the source.
		{"auth failed git", "", "fatal: Authentication failed for 'https://github.com/o/r.git/'", gh, "installErrorAuthGitHub"},
		{"could not read username", "", "fatal: could not read Username for 'https://git.internal.example': terminal prompts disabled", other, "installErrorAuth"},
		{"http 403", "", "The requested URL returned error: 403", other, "installErrorAuth"},
		{"http 401 github", "", "HTTP 401 Unauthorized", gh, "installErrorAuthGitHub"},
		{"ssh publickey denied is auth not writable", "", "git@github.com: Permission denied (publickey).", gh, "installErrorAuthGitHub"},

		// Source does not exist.
		{"git repo not found github", "", "fatal: repository 'https://github.com/o/missing.git/' not found", gh, "installErrorNotFoundGitHub"},
		{"git repo not found non-github", "", "remote: Repository not found.", other, "installErrorNotFound"},
		{"no such repository", "", "Fetch failed: there is no such repository, or it is private and this computer is not signed in to see it", gh, "installErrorNotFoundGitHub"},
		{"archive http 404", "", "HTTP 404: no such repository or ref, or it is private and no token was accepted", other, "installErrorNotFound"},
		{"skills not found in repo stays raw", "SKILLS_NOT_FOUND", "Requested skills not found: pdf. Available skills: docx", gh, ""},

		// Disk full.
		{"enospc unix", "IO_ERROR", "No space left on device (os error 28)", "", "installErrorDiskFull"},
		{"enospc windows localized", "IO_ERROR", "磁碟空間不足。 (os error 112)", "", "installErrorDiskFull"},
		{"git out of diskspace", "", "fatal: sha1 file write error. Out of diskspace", gh, "installErrorDiskFull"},
		{"fetch disk full", "", "the disk is full", gh, "installErrorDiskFull"},
		{"disk full text", "IO_ERROR", "disk full", "", "installErrorDiskFull"},

		// Target file or folder cannot be written.
		{"eacces unix", "IO_ERROR", "Permission denied (os error 13)", "", "installErrorNotWritable"},
		{"erofs unix", "IO_ERROR", "Read-only file system (os error 30)", "", "installErrorNotWritable"},
		{"access denied windows localized", "IO_ERROR", "存取被拒。 (os error 5)", "", "installErrorNotWritable"},
		{"failed to write config", "", "failed to write ~/.codex/config.toml: permission denied", "", "installErrorNotWritable"},
		{"eperm macos", "IO_ERROR", "Operation not permitted (os error 1)", "", "installErrorNotWritable"},

		// Anything else stays unchanged.
		{"missing skill md", "INVALID", "source has no SKILL.md", gh, ""},
		{"generic clone failed", "IO_ERROR", "clone failed", "anthropics/skills", ""},
		{"slot occupied", "", "A real directory or a foreign link already occupies this skill slot; it was not overwritten", gh, ""},
		{"empty", "", "", gh, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := InstallErrorKey(tc.code, tc.raw, tc.source); got != tc.want {
				t.Errorf("InstallErrorKey(%q, %q, %q) = %q, want %q", tc.code, tc.raw, tc.source, got, tc.want)
			}
		})
	}
}

// A source no route got through to answers only "Failed to access repository".
// The routes say why, and no words of theirs, as a proxy's 403, are taken for
// the source's.
func TestUnreachedSourceSaysWhy(t *testing.T) {
	err := &api.HTTPError{Status: 400, Body: &api.ErrorBody{Code: "CLONE_FAILED", Error: "Failed to access repository"}, Blocked: []api.Blocked{{
		Source: "https://github.com/o/r", Routes: []api.BlockedRoute{{Route: "git-https", Reason: "The requested URL returned error: 403"}},
	}}}
	r := SettleInstalls([]InstallResult{{AgentID: "claude"}}, api.InstallSkillResponse{}, err, "failed")[0]
	if want := "Failed to access repository\ngit-https: The requested URL returned error: 403"; r.Error != want {
		t.Errorf("raw text %q, want %q", r.Error, want)
	}
	if got := InstallErrorKey(r.Code, r.Error, "o/r"); got != "installErrorNetworkGitHub" {
		t.Errorf("worded as %q", got)
	}
}
