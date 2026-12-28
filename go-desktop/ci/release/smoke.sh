#!/usr/bin/env bash
# smoke.sh <assets> <version>: the files of a release that this system runs,
# started from the archives that are released. For a throwaway runner: on Linux it
# installs the packages. What updates an installed app is in go-desktop-upgrade.yml.
set -euo pipefail
[ -n "${GITHUB_ACTIONS:-}" ] || { echo "for a throwaway runner only" >&2; exit 2; }
assets=$(cd "$1" && pwd) version=${2#v}
apt=$(cd "$(dirname "$0")/../../.." && pwd)/scripts/ci-apt-install.sh # for a slow mirror
work=$(mktemp -d)
cd "$work"
export AGHUB_DATA_DIR=$work/data

ext='' pack=tar.gz
case "$RUNNER_OS-$RUNNER_ARCH" in
macOS-ARM64) triple=aarch64-apple-darwin ;;
macOS-X64) triple=x86_64-apple-darwin ;;
Linux-X64) triple=x86_64-unknown-linux-gnu ;;
Linux-ARM64) triple=aarch64-unknown-linux-gnu ;;
Windows-X64) triple=x86_64-pc-windows-msvc ext=.exe pack=zip ;;
Windows-ARM64) triple=aarch64-pc-windows-msvc ext=.exe pack=zip ;;
*) echo "nothing is released for $RUNNER_OS-$RUNNER_ARCH" >&2; exit 2 ;;
esac

says() { # <version it is> <command...>
	local want=$1 got
	shift
	got=$("$@" | tr -d '\r')
	[ "$got" = "$want" ] || { echo "$1 says $got, not $want" >&2; exit 1; }
	echo "ok   $got"
}
until_ok() { # <seconds> <command...>
	local end=$((SECONDS + $1))
	shift
	until "$@" >/dev/null 2>&1; do
		[ $SECONDS -lt $end ] || return 1
		sleep 0.5
	done
}

for name in agentbutler aghub-api; do
	if [ $pack = zip ]; then
		"$SYSTEMROOT/System32/tar.exe" -xf "$assets/$name-$triple.zip"
	else
		tar -xzf "$assets/$name-$triple.tar.gz"
	fi
	says "$name $version" "./$name$ext" --version
done
"./agentbutler$ext" --help >/dev/null

"./aghub-api$ext" --port 0 >api.log 2>&1 &
api=$!
until_ok 20 grep -q '^AGHUB_API_PORT=' api.log || { cat api.log; exit 1; }
port=$(tr -d '\r' <api.log | sed -n 's/^AGHUB_API_PORT=//p')
curl -fsS --max-time 20 -o agents.json "http://127.0.0.1:$port/api/v1/agents"
kill $api
grep -q '"claude"' agents.json
echo "ok   aghub-api answers"

if [ "$RUNNER_OS" = macOS ]; then
	mkdir disk
	hdiutil attach -quiet -nobrowse -readonly -mountpoint disk "$assets/AgentButler_${version}_aarch64.dmg"
	codesign --verify --deep --strict disk/AgentButler.app
	says "$version" /usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' disk/AgentButler.app/Contents/Info.plist
	# The disk image is arm64 only. Intel runs its standalone archive above.
	cli=disk/AgentButler.app/Contents/Resources/bin/agentbutler
	lipo "$cli" -verify_arch arm64
	if [ "$RUNNER_ARCH" = ARM64 ]; then
		says "agentbutler $version" "$cli" --version
	fi
	hdiutil detach -quiet -force "$work/disk"
fi

[ "$RUNNER_OS-$RUNNER_ARCH" = Linux-X64 ] || exit 0

# starts <what> <command...>: its window comes up, on a screen of its own.
window() { xwininfo -root -tree | grep -E '"AgentButler".* [0-9]{3,}x[0-9]{3,}\+'; }
starts() {
	local what=$1
	shift
	HOME=$work XDG_CONFIG_HOME=$work/config XDG_DATA_HOME=$work/share XDG_CACHE_HOME=$work/cache \
		GDK_BACKEND=x11 GSK_RENDERER=cairo dbus-run-session -- xvfb-run -a -s "-screen 0 1400x900x24" bash -c "$(declare -f until_ok window)"'
		"$@" -no-keyring >app.log 2>&1 &
		app=$!
		until_ok 90 window && kill -0 $app
		code=$?
		kill $app
		wait $app # or the next one finds it running, hands over and exits
		exit $code' _ "$@" || { cat app.log; echo "$what did not start" >&2; exit 1; }
	echo "ok   $what starts"
}
"$apt" "$assets/AgentButler_${version}_amd64.deb" xvfb x11-utils dbus-x11 >apt.log 2>&1 || { tail -20 apt.log; exit 1; }
# A prerelease is 0.2.0~rc.1 to Debian.
says "$(sed 's/-/~/' <<<"$version")" dpkg-query -W -f '${Version}' agentbutler
says "agentbutler $version" /opt/agentbutler/bin/agentbutler --version
starts "the .deb" /usr/bin/agentbutler-desktop
install -m 755 "$assets/AgentButler_${version}_amd64.AppImage" app.AppImage
says "agentbutler $version" ./app.AppImage --cli --version
starts "the AppImage" ./app.AppImage
