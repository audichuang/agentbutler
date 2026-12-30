package logic

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
)

// Matches git's "fatal: repository '<url>' not found" (go/internal/update/repository.go).
var repoNotFoundRe = regexp.MustCompile(`repository '[^']*' not found`)

// IsGitHubSource reports whether source points to github.com (including
// skills.sh "github/owner/repo" and bare "owner/repo" shorthand, which
// go/internal/git resolves to github.com).
func IsGitHubSource(source string) bool {
	s := strings.TrimSpace(source)
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "github/") || strings.HasPrefix(lower, "github:") {
		return true
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return false
		}
		return strings.ToLower(strings.TrimRight(u.Hostname(), ".")) == "github.com"
	}
	// SCP-like git@host:owner/repo.
	if at, colon := strings.IndexByte(s, '@'), strings.IndexByte(s, ':'); at >= 0 && colon > at {
		host := strings.ToLower(strings.TrimRight(s[at+1:colon], "."))
		return host == "github.com"
	}
	if strings.ContainsAny(s, `:\`) {
		return false
	}
	owner, repo, ok := strings.Cut(s, "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") {
		return false
	}
	if strings.Contains(owner, ".") || strings.HasPrefix(owner, "~") {
		return false
	}
	return true
}

// InstallErrorKey returns the translation key for a failed install row whose
// cause is recognised with certainty, or "" to keep the text as-is. It prefers
// the server error code and never overrides a refusal already worded by
// Env.WordRefusals (RefusalKey).
func InstallErrorKey(code, raw, source string) string {
	if RefusalKey(code) != "" {
		return ""
	}
	lower := strings.ToLower(raw)
	github := IsGitHubSource(source)
	pick := func(gh, other string) string {
		if github {
			return gh
		}
		return other
	}

	// 1. Server error codes with a certain cause.
	switch code {
	case api.CodeTimeout:
		return "requestTimedOut"
	case "SKILL_MUTATION_LOCK_BUSY":
		return "mutationBusy"
	case "SKILLS_INSTALL_TIMEOUT", CodeUnreached:
		return pick("installErrorNetworkGitHub", "installErrorNetwork")
	case "CLONE_FAILED":
		// go/internal/api/skills_git.go: repoFailure emits this exact suffix for auth failures.
		if strings.Contains(lower, "authentication required") {
			return pick("installErrorAuthGitHub", "installErrorAuth")
		}
	case "READ_ONLY_SCOPE":
		return "installErrorNotWritable"
	}

	// 2. Fallback to exact texts produced by Go/Rust/git/OS.
	switch {
	case strings.Contains(lower, "timed out waiting for the skill mutation lock"):
		return "mutationBusy"
	case isInstallDiskFull(lower):
		return "installErrorDiskFull"
	case isInstallAuth(lower):
		return pick("installErrorAuthGitHub", "installErrorAuth")
	case isInstallNotFound(lower):
		return pick("installErrorNotFoundGitHub", "installErrorNotFound")
	case isInstallNetwork(lower):
		return pick("installErrorNetworkGitHub", "installErrorNetwork")
	case isInstallNotWritable(lower):
		return "installErrorNotWritable"
	}
	return ""
}

func isInstallDiskFull(lower string) bool {
	return containsAny(lower,
		"no space left on device",
		"not enough space on the disk",
		"out of diskspace",
		"the disk is full",
		"disk full",
		"(os error 28)",
		"(os error 112)",
	)
}

func isInstallAuth(lower string) bool {
	return containsAny(lower,
		"authentication required",
		"authentication failed",
		"could not read username",
		"could not read password",
		"terminal prompts disabled",
		"returned error: 401",
		"returned error: 403",
		"http 401",
		"http 403",
		"permission denied (publickey)",
		"permission denied (keyboard-interactive",
		"permission denied (password",
	)
}

func isInstallNotFound(lower string) bool {
	return repoNotFoundRe.MatchString(lower) || containsAny(lower,
		"repository not found",
		"no such repository",
		"does not appear to be a git repository",
		"returned error: 404",
		"http 404",
	)
}

func isInstallNetwork(lower string) bool {
	return containsAny(lower,
		"could not resolve",
		"failed to connect",
		"unable to connect to ",
		"unable to look up ",
		"fetch failed: connection failed",
		"timed out",
		"operation too slow",
		"connect tunnel",
		"after connect",
		"transport error: ",
		"no such host",
		"connection refused",
		"connection reset",
		"network is unreachable",
		"host is unreachable",
		"no route to host",
		"i/o timeout",
	)
}

func isInstallNotWritable(lower string) bool {
	return containsAny(lower,
		"permission denied",
		"operation not permitted",
		"read-only file system",
		"access is denied",
		"failed to write",
		"(os error 13)",
		"(os error 30)",
		"(os error 5)",
		"(os error 1)",
	)
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
