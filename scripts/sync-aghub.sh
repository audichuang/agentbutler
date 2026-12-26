#!/usr/bin/env bash
# sync-aghub.sh <filtered-repo>: merges new work of the Go half of
# audichuang/aghub into the current branch. <filtered-repo> is that history as
# filtered by newrepo.sh from the newer source commit (the script and its private
# replacement list are kept outside this repository). Its commits still carry the
# old module paths, so they are renamed on a side commit first. That commit also
# descends from the renamed side of the last time (at first, the commit that
# added module-path.sh), which makes it the merge base: the renaming is then on
# both sides of the merge and conflicts with nothing.
set -euo pipefail
[ $# -eq 1 ] || { echo "usage: sync-aghub.sh <filtered-repo>" >&2; exit 2; }
source=$(cd "$1" && pwd)
cd "$(git rev-parse --show-toplevel)"
[ -z "$(git status --porcelain)" ] || { echo "sync-aghub.sh: the working tree is not clean" >&2; exit 1; }
git fetch -q --no-tags "$source" main
new=$(git rev-parse FETCH_HEAD)
if git merge-base --is-ancestor "$new" HEAD; then
    echo "nothing new"
    exit 0
fi
git merge-base HEAD "$new" >/dev/null ||
    { echo "sync-aghub.sh: no common history: was newrepo.sh or its list changed?" >&2; exit 1; }

tmp=$(mktemp -d)
trap 'git worktree remove --force "$tmp/wt" 2>/dev/null || true; rm -rf "$tmp"' EXIT
base=$(git log -1 --format=%H --grep='^Renamed-from: ')
[ -n "$base" ] || base=$(git log --diff-filter=A --format=%H -- scripts/module-path.sh | tail -1)
cp scripts/module-path.sh "$tmp/"
git worktree add -q --detach "$tmp/wt" "$new"
side=$(
    cd "$tmp/wt"
    bash "$tmp/module-path.sh"
    git checkout -q "$base" -- scripts/module-path.sh
    git add -A
    git commit-tree "$(git write-tree)" -p "$base" -p "$new" \
        -m "chore: 併入前改 Go module path" -m "Renamed-from: $new"
)
git merge --no-ff -m "merge: 併入 audichuang/aghub 的新改動" "$side"
echo "Merged. If crates/ changed in audichuang/aghub too, move go/ci/rust.pin."
