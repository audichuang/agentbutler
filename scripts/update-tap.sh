#!/usr/bin/env bash
# update-tap.sh <version>: sets the formula agentbutler and the cask agentbutler-app
# of audichuang/homebrew-tap to a published release, and pushes. Run it when the
# release of the tag is out. It changes nothing when the tap has that version.
set -euo pipefail
version=${1:?usage: update-tap.sh <version>}
version=${version#v}
work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT

[ "$(gh release view "v$version" -R audichuang/agentbutler --json isDraft,isPrerelease --jq '.isDraft or .isPrerelease')" = false ] ||
	{ echo "v$version is a draft or a prerelease" >&2; exit 1; }
gh release download "v$version" -R audichuang/agentbutler -p SHA256SUMS -D "$work"
git clone -q --depth 1 https://github.com/audichuang/homebrew-tap.git "$work/tap"
cd "$work/tap"
python3 - "$version" ../SHA256SUMS <<'EOF'
import re, sys

version, sums = sys.argv[1], {}
for line in open(sys.argv[2]):
    digest, name = line.split()
    sums[name.lstrip("*")] = digest


def replace(pattern, new, text, count):
    text, n = re.subn(pattern, new, text)
    assert n == count, f"{n} matches of {pattern}, not {count}"
    return text


for path, archives in ("Formula/agentbutler.rb", 4), ("Casks/agentbutler-app.rb", 0):
    text = open(path).read()
    text = replace(r'(?m)^  version ".*"', f'  version "{version}"', text, 1)
    if archives:
        text = replace(r'(v#\{version\}/([^"]+)"\s+sha256 ")[0-9a-f]{64}', lambda m: m[1] + sums[m[2]], text, archives)
    else:
        text = replace(r'(sha256 ")[0-9a-f]{64}', lambda m: m[1] + sums[f"AgentButler_{version}_aarch64.dmg"], text, 1)
    open(path, "w").write(text)
EOF
if git diff --quiet; then
	echo "the tap has $version already"
	exit
fi
brew style Formula/agentbutler.rb Casks/agentbutler-app.rb
git commit -qam "agentbutler $version"
git push -q
echo "the tap has $version now"
