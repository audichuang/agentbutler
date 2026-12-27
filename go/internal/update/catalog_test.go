package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/git"
	"github.com/audichuang/agentbutler/go/internal/output"
)

// spentQuota is GitHub's API with just enough of the hour's quota left to resolve
// a ref: every file after that is refused.
type spentQuota struct{ git.RepoFetchBackend }

var errSpent = &git.Error{Kind: git.KindRestFallback, Msg: "HTTP 403 fetching blob 0123"}

func (spentQuota) ReadTreeAndBlobs(git.RepoSnapshot, func(git.RepoTree) []string) (git.RepoTree, []git.Blob, error) {
	return git.RepoTree{}, nil, errSpent
}

// The listing of a scan goes over to git, as a fetch does, and the install out of
// it stays there. It used to end the scan, and the 403 read as a missing sign-in.
func TestCatalogGoesOverToGitWhenTheQuotaRunsOut(t *testing.T) {
	repo := t.TempDir()
	config := filepath.Join(t.TempDir(), "gitconfig")
	text := "[url \"" + filepath.ToSlash(repo) + "\"]\n\tinsteadOf = https://github.com/o/r\n[user]\n\tname = t\n\temail = t@t\n"
	if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := filepath.Join(repo, "skills", "one")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: one\ndescription: d\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-qm", "one"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}

	r := NewRepository(t.TempDir(), output.Log{})
	defer r.Close()
	rest := git.NewGitShallow(FetchTimeout)
	defer rest.Close()
	r.REST = spentQuota{rest}
	pinned, err := r.Resolve(SourceRef{Source: "https://github.com/o/r"}, "")
	if err != nil || !pinned.rest {
		t.Fatalf("resolve: %+v, %v", pinned, err)
	}
	commit := pinned.Snapshot.CommitOID
	skills, err := r.Catalog(pinned)
	if err != nil || len(skills) != 1 || skills[0].Name != "one" {
		t.Fatalf("catalog: %+v, %v", skills, err)
	}
	if r.RestFallback() != "rateLimited" || pinned.rest || pinned.Snapshot.CommitOID != commit {
		t.Errorf("fallback %q, pinned %+v", r.RestFallback(), pinned)
	}
	fetched, err := r.FetchSkills(pinned, []Folder{{Path: "skills/one"}})
	if err != nil {
		t.Fatal(err)
	}
	defer fetched.Remove()
	if _, err := os.Stat(filepath.Join(fetched.Root, "skills", "one", "SKILL.md")); err != nil {
		t.Error(err)
	}
}
