#!/usr/bin/env bash
# Runs the Rust CLI's own tests, crates/cli/tests of the checkout of
# rust-repo.sh, against the Go build.
#   go/ci/rust-cli-tests.sh          here: needs cargo, go and git, on Linux or macOS,
#                                    on Linux also dbus-run-session and gnome-keyring-daemon
#   go/ci/rust-cli-tests.sh <host>   the same in a copy of this checkout over ssh, removed
#                                    afterwards; it goes under $AGHUB_REMOTE_DIR (/tmp)
# Fails unless exactly the tests in rust-cli-tests-known.txt fail.
set -euo pipefail
cd "$(dirname "$0")/../.."

if [ $# -gt 0 ]; then
    host=$1
    dir=$(ssh -n "$host" "mktemp -d '${AGHUB_REMOTE_DIR:-/tmp}/agentbutler-cli-tests.XXXXXX'")
    trap 'ssh -n "$host" "rm -rf -- '"'$dir'"'"' EXIT
    git ls-files -z --cached --others --exclude-standard -- go |
        while IFS= read -r -d '' file; do
            if [ -e "$file" ] || [ -L "$file" ]; then printf '%s\0' "$file"; fi
        done | rsync -a --from0 --files-from=- ./ "$host:$dir/src/"
    # A login shell, for the PATH that has cargo and go.
    ssh -n "$host" "cd '$dir' && mkdir tmp && TMPDIR='$dir/tmp' bash -lc 'bash src/go/ci/rust-cli-tests.sh'"
    exit
fi

# The tests store credentials. On Linux they get a session bus and a keyring of
# their own, or they would write to the real one, or find none on a CI runner.
if [ "$(uname -s)" = Linux ] && [ -z "${AGHUB_THROWAWAY_KEYRING:-}" ]; then
    AGHUB_THROWAWAY_KEYRING=$(mktemp -d)
    export AGHUB_THROWAWAY_KEYRING
    trap 'rm -rf "$AGHUB_THROWAWAY_KEYRING"' EXIT
    dbus-run-session -- bash -c 'printf ci | XDG_DATA_HOME=$AGHUB_THROWAWAY_KEYRING gnome-keyring-daemon --unlock \
        --components=secrets --control-directory="$AGHUB_THROWAWAY_KEYRING/control" >/dev/null && exec bash go/ci/rust-cli-tests.sh'
    exit
fi

bash go/ci/rust-repo.sh
work=$(cd "$(mktemp -d)" && pwd -P)
trap 'rm -rf "$work"' EXIT
rust=$work/rust
mkdir "$work/home" "$work/tmp" "$rust"
git -C rust archive HEAD | tar -x -C "$rust"

# Use our command and skill directory in the fixtures and assertions. Keep
# Cargo's binary lookup and the shared .aghub-mutation.lock name intact.
# Two batch deletion tests build their master in a shared core fixture.
find "$rust/crates/cli/tests" "$rust/crates/core/src/testing.rs" -name '*.rs' -exec perl -pi -e 's/\baghub-cli\b/agentbutler/g unless /cargo_bin/; s/\.aghub(?![\w-])/.agentbutler/g' {} +

# Use Kiro's private slot in place of Gemini CLI's. Give it a real project
# referrer in both permutations so all 15 deletion assertions still run.
# Rust's reader sees the retired id as disabled in a Go allow-list.
perl -pi -e '
    s/gemini/kiro/g;
    s/"codex,opencode,cline,copilot,cursor,pi,warp,grok,omp,zcode,dsh"/"codex,antigravity,opencode,cline,copilot,cursor,pi,warp,grok,omp,zcode,dsh"/;
    if (/^fn test_cli_delete_skills_agent_order_independence/ .. /^}/) {
        s/"\.grok", "\.omp"\]/".grok", ".omp", ".kiro"]/;
    }
    s/AgentType::ALL\.len\(\)/AgentType::ALL.iter().filter(|a| **a != aghub_core::AgentType::Gemini).count()/;
    s/BTreeSet::from\(\["claude"\.to_string\(\)\]\)/BTreeSet::from(["claude".to_string(), "gemini".to_string()])/;
' "$rust/crates/cli/tests/cli_tests.rs"

# The tag gives the Go build the environment hooks of a Rust debug build.
(cd go && CGO_ENABLED=0 go build -trimpath -tags testhooks -o "$work/agentbutler" ./cmd/agentbutler)
# One program per file in rust/crates/cli/tests; the unit tests in src are Rust internals.
# The dependencies unoptimized, unlike in its profile: only the tests themselves run,
# and optimizing takes three quarters of the build.
(cd "$rust" && CARGO_INCREMENTAL=0 nice -n 15 cargo test --quiet --no-run --locked -j "${JOBS:-6}" -p aghub-cli --test '*' \
    --config 'profile.dev.package."*".opt-level=0' --message-format json) >"$work/build.json"
programs=$(grep '"kind":\["test"\]' "$work/build.json" | sed -n 's/.*"executable":"\([^"]*\)".*/\1/p')
files=$(find "$rust/crates/cli/tests" -maxdepth 1 -name '*.rs' | wc -l)
if [ "$(wc -w <<<"$programs")" -ne "$files" ]; then
    echo "expected $((files)) test programs, cargo built: $programs"
    exit 1
fi

path=$(dirname "$(command -v git)"):/usr/bin:/bin
run() { # cli program args...
    (cd "$rust/crates/cli" && env -i PATH="$path" HOME="$work/home" TMPDIR="$work/tmp" \
        ${DBUS_SESSION_BUS_ADDRESS:+"DBUS_SESSION_BUS_ADDRESS=$DBUS_SESSION_BUS_ADDRESS"} \
        "CARGO_BIN_EXE_aghub-cli=$1" "$2" --test-threads "${JOBS:-6}" "${@:3}")
}

status=0
: >"$work/failed"
for program in $programs; do
    name=$(basename "$program")
    # Without the Go build in place nothing may pass, or it is the Rust one that was tested.
    if run /nonexistent "$program" --exact test_agent_list_unknown_agent_fails | grep -q '1 passed'; then
        echo "$name does not run the program it is given"
        exit 1
    fi
    # gnome-keyring-daemon has died under several clients at once: these take turns.
    run "$work/agentbutler" "$program" --skip inference_ >"$work/$name.log" 2>&1 || true
    JOBS=1 run "$work/agentbutler" "$program" inference_ >>"$work/$name.log" 2>&1 || true
    grep '^test result: ' "$work/$name.log" || true
    if [ "$(grep -c '^test result: ' "$work/$name.log")" -ne 2 ]; then
        tail -n 40 "$work/$name.log"
        exit 1
    fi
    sed -n 's/^test \(.*\) \.\.\. FAILED$/\1/p' "$work/$name.log" >>"$work/failed"
done
sort -u "$work/failed" -o "$work/failed"
sed 's/[[:space:]]*#.*//; /^$/d' go/ci/rust-cli-tests-known.txt | sort -u >"$work/known"

while read -r test; do
    echo "FAILED, not in rust-cli-tests-known.txt: $test"
    awk -v head="---- $test stdout ----" '/^---- |^failures:$/ {on = $0 == head} on' "$work"/*.log
    status=1
done < <(comm -23 "$work/failed" "$work/known")
while read -r test; do
    echo "in rust-cli-tests-known.txt, but it did not fail: $test"
    status=1
done < <(comm -13 "$work/failed" "$work/known")
exit $status
