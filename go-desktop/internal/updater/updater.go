// Package updater updates the app in place from the feed the Tauri build reads:
// the same latest.json, signatures and artifacts, so one release serves both.
// MyGo's own updater has a manifest and a signature format of its own.
package updater

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/audichuang/agentbutler/go/server"
	"github.com/egoist/mygo/netproxy"
	"golang.org/x/crypto/blake2b"
)

// Set by ci/release from plugins.updater of the Tauri configuration, the only
// place that names them. A build without them does not update itself.
var publicKey, endpoint string

// Enabled reports that this build can update itself.
func Enabled() bool { return publicKey != "" && endpoint != "" && installed() }

const (
	maxFeed = 1 << 20
	// maxDownload only stops a server that never ends; releases are 20-40 MB.
	maxDownload = 1 << 30
)

// Update is a newer release.
type Update struct {
	Version   string
	url       string
	signature signature
}

// platformKeys are the names of this system's artifact in the feed, first choice
// first, as tauri-plugin-updater looks them up.
func platformKeys(goos, goarch string) []string {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[goarch]
	switch goos {
	case "darwin":
		return []string{"darwin-" + arch + "-app", "darwin-" + arch}
	case "windows":
		return []string{"windows-" + arch + "-nsis", "windows-" + arch}
	}
	return nil
}

// Check returns the release on offer, nil when current is as new.
func Check(ctx context.Context, current string) (*Update, error) {
	return check(ctx, endpoint, current, platformKeys(runtime.GOOS, runtime.GOARCH))
}

func check(ctx context.Context, endpoint, current string, keys []string) (*Update, error) {
	var body strings.Builder
	if err := server.DownloadRelease(ctx, client, endpoint, &body, maxFeed, nil); err != nil {
		return nil, err
	}
	var feed struct {
		Version   string
		Platforms map[string]struct{ URL, Signature string }
	}
	if err := json.Unmarshal([]byte(body.String()), &feed); err != nil {
		return nil, fmt.Errorf("%s: %w", endpoint, err)
	}
	version := strings.TrimPrefix(feed.Version, "v")
	order, err := compare(version, current)
	if err != nil || order <= 0 {
		return nil, err
	}
	for _, key := range keys {
		if p, ok := feed.Platforms[key]; ok {
			sig, err := parseSignature(p.Signature)
			return &Update{version, p.URL, sig}, err
		}
	}
	return nil, fmt.Errorf("version %s has no download for this system (%s)", version, strings.Join(keys, ", "))
}

// Install downloads and verifies u and puts it in place of the running app.
// percent is -1 while the size is unknown. On Windows the app must quit
// afterwards: the installer started here waits for that and starts the new one.
func (u *Update) Install(ctx context.Context, progress func(percent int)) error {
	dir, err := os.MkdirTemp("", "aghub-"+u.Version+"-updater-")
	if err != nil {
		return err
	}
	file, err := u.download(ctx, dir, publicKey, progress)
	if err == nil {
		err = install(file)
	}
	if err != nil || runtime.GOOS != "windows" { // there the installer still runs from it
		os.RemoveAll(dir)
	}
	return err
}

// download returns a file in dir that is u, verified. Only a buffer of it is
// ever in memory.
func (u *Update) download(ctx context.Context, dir, publicKey string, progress func(int)) (string, error) {
	// Windows runs it, and shows this name while it does.
	path := filepath.Join(dir, "aghub-"+u.Version+"-installer.exe")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	digest, _ := blake2b.New512(nil) // fails for a bad key only
	err = server.DownloadRelease(ctx, client, u.url, io.MultiWriter(file, digest), maxDownload, progress)
	if closed := file.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return "", err
	}
	return path, u.signature.verify(publicKey, digest.Sum(nil), u.Version)
}

// client picks the proxy as MyGo does: that follows PAC scripts on macOS too,
// which the server does not.
var client = server.ReleaseClient(netproxy.System)

// compare orders two semantic versions.
func compare(a, b string) (int, error) {
	x, xPre, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	y, yPre, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	for i := range x {
		if c := cmp.Compare(x[i], y[i]); c != 0 {
			return c, nil
		}
	}
	// A release is newer than its prereleases.
	if xPre == "" || yPre == "" {
		return cmp.Compare(len(yPre), len(xPre)), nil
	}
	p, q := strings.Split(xPre, "."), strings.Split(yPre, ".")
	for i := range min(len(p), len(q)) {
		m, mErr := strconv.ParseUint(p[i], 10, 64)
		n, nErr := strconv.ParseUint(q[i], 10, 64)
		var c int
		switch {
		case mErr == nil && nErr == nil:
			c = cmp.Compare(m, n)
		case mErr == nil: // numbers come before words
			c = -1
		case nErr == nil:
			c = 1
		default:
			c = cmp.Compare(p[i], q[i])
		}
		if c != 0 {
			return c, nil
		}
	}
	return cmp.Compare(len(p), len(q)), nil
}

func parseVersion(v string) (numbers [3]uint64, pre string, err error) {
	core, _, _ := strings.Cut(v, "+")
	core, pre, _ = strings.Cut(core, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return numbers, "", fmt.Errorf("%q is not a version", v)
	}
	for i, part := range parts {
		if numbers[i], err = strconv.ParseUint(part, 10, 64); err != nil {
			return numbers, "", fmt.Errorf("%q is not a version", v)
		}
	}
	return numbers, pre, nil
}
