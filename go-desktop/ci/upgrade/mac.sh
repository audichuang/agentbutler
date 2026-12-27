#!/usr/bin/env bash
# mac.sh <releases> <out>: the app in a folder of the user takes the next version
# through its own updater. <releases> has $FIRST and $NEXT of ci/release. For a
# throwaway runner: it writes into the home folder.
set -euo pipefail
[ -n "${GITHUB_ACTIONS:-}" ] || { echo "for a throwaway runner only" >&2; exit 2; }
releases=$(cd "$1" && pwd)
mkdir -p "$2"
out=$(cd "$2" && pwd)
here=$(cd "$(dirname "$0")" && pwd)
apps=$RUNNER_TEMP/Apps
app=$apps/AgentButler.app
exe=$app/Contents/MacOS/AgentButler
prefs="$HOME/Library/Application Support/com.audichuang.agentbutler/store.json"
log=$HOME/Library/Logs/com.audichuang.agentbutler/agentbutler.log
first=${FIRST:?} next=${NEXT:?}
failed=0

say() { echo "$*" | tee -a "$out/mac.txt"; }
check() { # <what> <command...>
	local what=$1
	shift
	if "$@" >/dev/null 2>&1; then say "ok   $what"; else say "FAIL $what"; failed=1; fi
}
same() { # <what> <got> <want>
	if [ "$2" = "$3" ]; then say "ok   $1: $2"; else say "FAIL $1: $2, want $3"; failed=1; fi
}
until_ok() { # <seconds> <command...>
	local end=$((SECONDS + $1))
	shift
	until "$@" >/dev/null 2>&1; do
		[ $SECONDS -lt $end ] || return 1
		sleep 0.5
	done
}
pid() { pgrep -f "^$exe" | head -1; }
running() { [ -n "$(pid)" ]; }
version() { /usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$app/Contents/Info.plist"; }
another() { local p; p=$(pid) || return 1; [ "$p" != "$1" ]; }
is_version() { [ "$(version)" = "$1" ] && running; }
shot() { screencapture -x "$out/$1.png" || true; }
pref() { python3 -c 'import json,sys; print(json.dumps(json.load(open(sys.argv[1])).get(sys.argv[2]), sort_keys=True))' "$prefs" "$1"; }
word() { python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))[sys.argv[2]])' "$here/../../internal/assets/locales/zh-Hant.json" "$1"; }
serve() { cp "$releases/$1/latest-darwin.json" "$served/latest.json"; }
# press <role> <name>: in the window, once it is there.
press() { until_ok 20 "$out/axdrive" press "$(pid)" "$1" "$2" || { say "no $1 $2"; "$out/axdrive" dump "$(pid)" >"$out/tree.txt" || true; return 1; }; }
shows() { "$out/axdrive" dump "$(pid)" | grep -qF "$1"; }

mkdir -p "$HOME/.claude/skills/pdf" "$apps"
printf -- '---\nname: pdf\ndescription: Reads PDF files.\n---\n\n# pdf\n' >"$HOME/.claude/skills/pdf/SKILL.md"
swiftc -O "$here/../../scripts/axdrive.swift" -o "$out/axdrive"
"$out/axdrive" trusted || say "     this runner does not allow Accessibility"
served=$RUNNER_TEMP/served
mkdir -p "$served"
cp -R "$releases"/* "$served"
node "$here/server.mjs" "$served" >"$out/server.log" 2>&1 &
server=$!
until_ok 15 curl -fs "http://127.0.0.1:8421/$next/latest-darwin.json"
finish() {
	shot end
	cp "$log" "$out/app.log" || true
	cp "$prefs" "$out/store.json" || true
	kill "$server" 2>/dev/null || true
	pkill -f "^$exe" 2>/dev/null || true
}
trap finish EXIT

say "== the app, with settings of its user"
mkdir -p "$(dirname "$prefs")"
cat >"$prefs" <<'EOF'
{"version":7,"theme":"dark","language":"zh-Hant","starredSkills":["pdf"],"skillTags":{"pdf":["work"]},
"projects":[{"id":"11111111-1111-4111-8111-111111111111","name":"demo","path":"/tmp/demo"}],
"onboardingProgress":{"hasSeenWelcome":true}}
EOF
kept() { for key in theme language starredSkills skillTags projects; do pref "$key"; done; }
data=$(kept)
tar -xzf "$releases/$first/AgentButler_${first}_aarch64.app.tar.gz" -C "$apps"
open "$app"
until_ok 30 is_version "$first" || { say "FAIL $first does not run"; exit 1; }
same "the identifier" "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$app/Contents/Info.plist")" com.audichuang.agentbutler
check "the project is in the window" until_ok 20 shows demo
check "the window is in Traditional Chinese" until_ok 20 shows "$(word settings)"
check "the log is under its identifier" grep -q 'embedded API server port' "$log"
open "aghub://import?type=skill&source=owner/repo&name=probe"
check "a deep link reaches it" until_ok 20 shows probe
shot link
"$out/axdrive" key "$(pid)" esc || true

say "== it updates itself"
press Button "$(word settings)"
press '*' "$(word application)"
node "$here/spoil.mjs" "$releases/$next/latest-darwin.json" "$served/latest.json"
press Button "$(word checkForUpdates)"
if until_ok 20 shows "$next"; then press Button "$(word downloadAndInstall)"; fi
check "a changed signature is refused" until_ok 40 shows "$(word updateError)"
shot refused
same "and changes nothing" "$(version)" "$first"
serve "$next"
press Button "$(word checkAgain)"
check "the next version is offered" until_ok 20 shows "$next"
shot offered
before=$(pid)
press Button "$(word downloadAndInstall)"
check "it asks for the restart" until_ok 60 shows "$(word restartNow)"
shot installed
same "installed" "$(version)" "$next"
same "updated CLI" "$("$app/Contents/Resources/bin/agentbutler" --version)" "agentbutler $next"
press Button "$(word restartNow)"
check "it starts again" until_ok 40 another "$before"
sleep 4
shot restarted
press Button "$(word settings)"
press '*' "$(word application)"
check "as the new version" until_ok 20 shows "$next"
press Button "$(word checkForUpdates)"
check "which is up to date" until_ok 20 shows "$(word noUpdatesAvailable)"
serve "$first"
press Button "$(word checkAgain)"
sleep 3
check "an older version is not offered" shows "$(word noUpdatesAvailable)"
same "nothing beside it" "$(ls -A "$apps")" AgentButler.app
same "nor in the temporary folder" "$(ls -d "$TMPDIR"/agentbutler-update-* 2>/dev/null)" ""

check "the signature holds" codesign --verify --deep --strict "$app"
same "the user's settings" "$(kept)" "$data"
check "the project is in the window" until_ok 20 shows demo
exit $failed
