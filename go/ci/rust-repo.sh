#!/usr/bin/env bash
# rust-repo.sh: checks out audichuang/aghub, the Rust build this one is measured
# against, at the commit of rust.pin, into rust/ of this repository (ignored by
# git). The tests that compare with its sources and the old desktop app of the
# upgrade test come from there. rust.pin is the one place that names the commit.
set -euo pipefail
cd "$(dirname "$0")/../.."
pin=$(tr -d '\r\n' <go/ci/rust.pin)
[ -d rust/.git ] || git init -q rust
[ "$(git -C rust rev-parse -q --verify HEAD || true)" != "$pin" ] || exit 0
git -C rust config core.autocrlf false
git -C rust config core.longpaths true
git -C rust fetch -q --depth 1 https://github.com/audichuang/aghub "$pin"
git -C rust checkout -q --force --detach "$pin"
