package update

// The bookkeeping of the three routes: which failures the ZIP download can get
// around, what already failed for a host, and what to say when all did.

import (
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/audichuang/agentbutler/go/internal/git"
	"github.com/audichuang/agentbutler/go/internal/output"
	"github.com/audichuang/agentbutler/go/internal/paste"
	"github.com/audichuang/agentbutler/go/internal/skills"
)

// FetchTimeout bounds a git fetch.
var FetchTimeout = 30 * time.Second

// Repositories opens the repositories of one run: a command or a request. They
// share what of the network failed, so that later sources do not wait for it
// again. The next run asks anew: a server outlives an outage.
func Repositories(cacheDir string, log output.Log) func() *Repository {
	failed := new(sync.Map)
	return func() *Repository {
		r := NewRepository(cacheDir, log)
		r.failed = failed
		return r
	}
}

// ForgetFailures starts a new run with a repository kept from another.
func (r *Repository) ForgetFailures() { r.failed = new(sync.Map) }

func failedKey(route string, source git.SourceRef) string {
	u, err := url.Parse(source.URL)
	if err != nil {
		return route + " " + source.URL
	}
	return route + " " + strings.ToLower(u.Host)
}

func (r *Repository) blockedBy(route string, source git.SourceRef) error {
	if r.Archive == nil {
		return nil
	}
	why, _ := r.failed.Load(failedKey(route, source))
	err, _ := why.(error)
	return err
}

// block remembers a failure of the network itself, which every repository of the
// host would meet and wait for. An answer of the server is about one repository.
// internal/git remembers a git that hangs.
func (r *Repository) block(route string, source git.SourceRef, err error) {
	if ofTheNetwork(err) {
		r.failed.Store(failedKey(route, source), err)
	}
}

func ofTheNetwork(err error) bool {
	for line := range strings.Lines(err.Error()) {
		if strings.HasPrefix(line, "remote:") || strings.Contains(line, "The requested URL returned error") ||
			strings.Contains(line, git.ButAnswers) {
			continue
		}
		for _, marker := range []string{"Failed to run git: ", "timed out", "Operation too slow", "Could not resolve",
			"Failed to connect", "CONNECT tunnel", "after CONNECT", "transport error: "} {
			if strings.Contains(line, marker) {
				return true
			}
		}
	}
	return false
}

// archiveCanHelp: git was stopped by something a plain download gets around.
func (r *Repository) archiveCanHelp(source git.SourceRef, auth *git.Credentials, err error) bool {
	if r.Archive == nil || !strings.HasPrefix(source.URL, "https://") || git.DiskFull(err) {
		return false
	}
	var local *git.Error
	if errors.As(err, &local) && local.Kind == git.KindTempDirFailed {
		return false
	}
	var downloads func() bool
	if auth != nil {
		downloads = func() bool {
			_, err := r.Archive.AdvertiseTip(source, auth)
			return err == nil
		}
	}
	return git.Obstructed(source.URL, err, downloads)
}

// gitOrZip asks git, and the web's ZIP when git was stopped by something a plain
// download gets around. A git that was cut short may just be slow: where the ZIP
// is no help, it gets all its time after all. So does one that hung in an earlier
// run and was not asked in this one. gitErr is why the ZIP was needed.
func gitOrZip[T any](r *Repository, source git.SourceRef, auth *git.Credentials, restErr error,
	viaGit, viaZip func() (T, error)) (out T, gitErr, err error) {
	unasked := false
	if gitErr = r.blockedBy("git", source); gitErr == nil {
		if hang, _ := git.Hangs(source.URL); hang.After > 0 && r.Archive != nil {
			gitErr, unasked = hang, true
		} else if out, gitErr = viaGit(); gitErr == nil {
			return out, nil, nil
		}
	}
	var zipErr error // nil when a ZIP was never the answer
	if r.archiveCanHelp(source, auth, gitErr) {
		r.block("git", source, gitErr)
		if out, zipErr = viaZip(); zipErr == nil {
			r.stoodIn(source, gitErr)
			return out, gitErr, nil
		}
	}
	if unasked || git.CutShort(source.URL, gitErr) {
		r.Log.Debugf("skill repo: git was cut short and nothing else helps, giving it all its time")
		if gitErr = git.Unhurried(source.URL, func() (err error) { out, err = viaGit(); return err }); gitErr == nil {
			return out, nil, nil
		}
		if r.archiveCanHelp(source, auth, gitErr) {
			r.block("git", source, gitErr)
		} else {
			zipErr = nil
		}
	}
	if zipErr == nil {
		return out, gitErr, mapGitError(gitErr)
	}
	return out, gitErr, r.everyRouteFailed(source, restErr, gitErr, zipErr)
}

// ByHand is what the user wanted, as the command that does it from a ZIP they
// downloaded.
type ByHand struct {
	paste.Sync
	None bool // that command cannot do it
}

// Consent has the command say yes to what m does.
func (b *ByHand) Consent(yes bool, m skills.Mutation) {
	b.Yes, b.OverwriteEdits, b.AcceptFindings = yes, m.OverwriteEdits, m.AcceptFindings
}

// everyRouteFailed says what was tried and how to get the skills anyway.
func (r *Repository) everyRouteFailed(source git.SourceRef, restErr, gitErr, zipErr error) error {
	if git.DiskFull(zipErr) {
		return errDiskFull
	}
	var b strings.Builder
	blocked := &git.Blocked{Source: git.RedactURLUserinfo(strings.TrimSuffix(source.URL, ".git"))}
	if source.Ref != nil {
		blocked.Ref = *source.Ref
	}
	tried := func(route, reason string) {
		blocked.Routes = append(blocked.Routes, git.BlockedRoute{Route: route, Reason: git.RedactURLUserinfo(reason)})
	}
	b.WriteString("could not fetch the source. Routes tried:")
	if restErr != nil {
		tried("github-api", restReason(restErr))
		b.WriteString("\n  GitHub API: " + restReason(restErr))
	}
	tried("git-https", git.Reason(gitErr))
	b.WriteString("\n  git: " + git.Reason(gitErr))
	address, known := git.DownloadURL(source)
	blocked.Download = git.RedactURLUserinfo(address)
	zip := zipErr.Error()
	var archive *git.ArchiveError
	if errors.As(zipErr, &archive) {
		zip = archive.Msg
	}
	where := "Download " + address + " in a browser"
	if !known {
		// A 404 at a guessed address does not mean that the repository is missing.
		if strings.HasPrefix(zip, "HTTP 404") {
			zip = "HTTP 404 at the address Gitea and Forgejo use"
		}
		where = "aghub does not know where this host offers ZIP downloads. If the repository's page has one, download it in a browser"
	}
	tried("zip-download", zip)
	b.WriteString("\n  ZIP download: " + zip)
	if r.ByHand.None {
		b.WriteString("\nA downloaded ZIP cannot do this: try again on a network where one of these works.")
	} else {
		sync := r.ByHand.Sync
		sync.Source, sync.Archive, sync.Ref = strings.TrimSuffix(source.URL, ".git"), true, source.Ref
		b.WriteString("\n" + where + ", then run:\n  " + sync.String())
	}
	r.observe(blocked)
	return &FetchError{Detail: git.RedactURLUserinfo(b.String()), Blocked: blocked, Network: ofTheNetwork(gitErr)}
}

// selectedFolders are the folders whose content a fetch answers for.
func selectedFolders(installed []Folder, paths []string) []string {
	out := []string{}
	for _, item := range installed {
		out = append(out, string(item.Path))
	}
	for _, p := range paths {
		if p == "CHANGELOG.md" {
			continue
		}
		// plan asks for single SKILL.md files too; their folder is what counts.
		if isSkillMD(p) || strings.HasSuffix(p, "/.ignore") || p == ".ignore" {
			p = p[:max(strings.LastIndex(p, "/"), 0)]
		}
		out = append(out, p)
	}
	return out
}
