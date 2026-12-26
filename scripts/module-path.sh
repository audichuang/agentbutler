#!/usr/bin/env bash
# Renames the Go module paths of audichuang/aghub to this repository's, in the
# files of the checkout it is run in. Only import and module paths and the -X
# flags that name them; safe to run again, as after taking in new work
# (scripts/sync-aghub.sh).
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
old='github\.com/audichuang/aghub/go(-desktop)?([/" ]|$)'
files=$(git grep -lE "$old" -- ':!scripts/module-path.sh') || exit 0
printf '%s\n' "$files" | tr '\n' '\0' |
    xargs -0 perl -pi -e 's{github\.com/audichuang/aghub/go(?=(?:-desktop)?(?:[/" ]|$))}{github.com/audichuang/agentbutler/go}g'
