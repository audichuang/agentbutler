#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
    printf 'gofmt needed:\n%s\n' "$unformatted" >&2
    exit 1
fi
# Side by side, and with the dependencies built unoptimized: vet only wants their
# types, and a few huge ones (modernc.org/libc) keep one processor busy.
vet() { # <os>
    GOOS=$1 go vet -gcflags='all=-N -l' ./... && GOOS=$1 go vet -gcflags='all=-N -l' -tags strict ./internal/parity
}
vet linux & linux=$!
vet darwin & darwin=$!
vet windows & windows=$!
failed=
wait $linux || failed+=" linux"
wait $darwin || failed+=" darwin"
wait $windows || failed+=" windows"
[ -z "$failed" ] || { echo "go vet failed for:$failed" >&2; exit 1; }
go mod tidy -diff
# Installed for the host first: `go run` under another GOOS would build the tool
# itself for that OS. GOTOOLCHAIN=auto: it may need a newer Go than ours.
bin=$(mktemp -d)
GOBIN=$bin GOTOOLCHAIN=auto go install "golang.org/x/vuln/cmd/govulncheck@$GOVULNCHECK_VERSION"
for os in linux darwin windows; do
    echo "govulncheck ($os)"
    GOOS=$os "$bin/govulncheck" ./...
done
