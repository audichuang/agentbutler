// Package selfupdate replaces the running agentbutler with a newer release and
// tells whether there is one. Go only: the Rust CLI has nothing like it.
package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/audichuang/agentbutler/go/internal/atomicfile"
	"github.com/audichuang/agentbutler/go/internal/git"
	"github.com/audichuang/agentbutler/go/internal/paths"
)

// Releases is where the releases are; a variable for the tests.
var Releases = "https://github.com/audichuang/agentbutler/releases"

const (
	// maxArchive only stops a server that never ends; an archive is some 7 MB.
	maxArchive = 200 << 20
	program    = "agentbutler"
)

// Who else updates a copy of the program.
const (
	Homebrew = "homebrew"
	Desktop  = "desktop"
)

var release = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z.-]+)?$`)

// Released reports a version that a release has, not a build from source.
func Released(version string) bool { return release.MatchString(version) }

// Newer reports that version a comes after b. A prerelease comes before its
// release, and two of one release are not told apart: "latest" is never one.
func Newer(a, b string) bool {
	x, y := release.FindStringSubmatch(a), release.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		m, _ := strconv.ParseUint(x[i], 10, 64)
		n, _ := strconv.ParseUint(y[i], 10, 64)
		if m != n {
			return m > n
		}
	}
	return x[4] == "" && y[4] != ""
}

// Executable is the running program with its links resolved.
func Executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return paths.ResolveExisting(exe), nil
}

// Manager is who updates the copy at exe, "" when it does so itself: a file
// replaced under Homebrew or the desktop app is put back by their next update.
func Manager(exe string) string {
	if strings.Contains(filepath.ToSlash(exe), "/Cellar/"+program+"/") {
		return Homebrew
	}
	// The setup of the desktop app has it in bin, beside the app.
	app := filepath.Dir(filepath.Dir(exe))
	if runtime.GOOS == "windows" && strings.EqualFold(filepath.Base(filepath.Dir(exe)), "bin") &&
		paths.Exists(filepath.Join(app, "aghub.exe")) && paths.Exists(filepath.Join(app, "uninstall.exe")) {
		return Desktop
	}
	return ""
}

func client() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableCompression = true // the body is an archive, whatever a host labels it
	t.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: git.ThroughProxy(t)}
}

// Latest is the version of the newest release. It follows the release page's
// redirect, as GitHub's API allows few requests without a token.
func Latest(ctx context.Context) (string, error) {
	c := client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, Releases+"/latest", nil)
	if err != nil {
		return "", err
	}
	res, err := c.Do(req)
	if err != nil {
		return "", err
	}
	res.Body.Close()
	_, version, ok := strings.Cut(res.Header.Get("Location"), "/releases/tag/v")
	if !ok || !Released(version) {
		return "", fmt.Errorf("%s/latest names no release (HTTP %s)", Releases, res.Status)
	}
	return version, nil
}

func fetch(ctx context.Context, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	res, err := client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %s", address, res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download interrupted: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: larger than %d bytes", address, limit)
	}
	return data, nil
}

// archive is the name of this system's file, as go/ci/pack.sh has it.
func archive() (string, error) {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	system := map[string]string{
		"darwin": "apple-darwin.tar.gz", "linux": "unknown-linux-gnu.tar.gz", "windows": "pc-windows-msvc.zip",
	}[runtime.GOOS]
	if arch == "" || system == "" {
		return "", fmt.Errorf("there is no release for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return program + "-" + arch + "-" + system, nil
}

// Install downloads version, checks it and puts it in place of exe. Whatever
// fails, exe stays as it is.
func Install(ctx context.Context, version, exe string) error {
	name, err := archive()
	if err != nil {
		return err
	}
	from := Releases + "/download/v" + version + "/"
	sums, err := fetch(ctx, from+"SHA256SUMS", 1<<20)
	if err != nil {
		return err
	}
	data, err := fetch(ctx, from+name, maxArchive)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	if want := listed(string(sums), name); want != hex.EncodeToString(sum[:]) {
		return fmt.Errorf("%s does not match its checksum in SHA256SUMS; nothing was changed", name)
	}
	content, err := unpack(name, data)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return replace(ctx, exe, version, content)
}

func listed(sums, name string) string {
	for line := range strings.Lines(sums) {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return f[0]
		}
	}
	return ""
}

// unpack returns the program in the archive.
func unpack(name string, data []byte) ([]byte, error) {
	if strings.HasSuffix(name, ".zip") {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		f, err := z.Open(program + ".exe")
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(io.LimitReader(f, maxArchive))
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	for r := tar.NewReader(gz); ; {
		h, err := r.Next()
		if err != nil {
			return nil, fmt.Errorf("no %s in it: %w", program, err)
		}
		if h.Name == program {
			return io.ReadAll(io.LimitReader(r, maxArchive))
		}
	}
}

// replace starts the new program once before it takes the place of exe: one that
// this machine or its policy does not run must not replace one that works.
func replace(ctx context.Context, exe, version string, content []byte) (err error) {
	Clean(exe)
	f, err := os.CreateTemp(filepath.Dir(exe), ".agentbutler-new-*"+filepath.Ext(exe))
	if err != nil {
		return err
	}
	fresh := f.Name()
	defer func() {
		if err != nil {
			os.Remove(fresh)
		}
	}()
	_, err = f.Write(content)
	if err = errors.Join(err, f.Chmod(0o755), f.Sync(), f.Close()); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute) // a virus scanner reads it first
	defer cancel()
	out, err := exec.CommandContext(ctx, fresh, "--version").Output()
	if err != nil {
		return fmt.Errorf("the new version does not start here, so the old one stays: %w", err)
	}
	if got := strings.TrimSpace(string(out)); got != program+" "+version {
		return fmt.Errorf("the download says it is %q, not %s %s; the old one stays", got, program, version)
	}
	if runtime.GOOS != "windows" {
		return paths.Rename(fresh, exe)
	}
	// Windows does not replace a program that runs, but renames it.
	old := exe + ".old-" + strconv.Itoa(os.Getpid())
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(fresh, exe); err != nil {
		return errors.Join(err, os.Rename(old, exe))
	}
	return nil
}

// Clean removes the programs that earlier updates on Windows moved aside.
func Clean(exe string) {
	entries, _ := os.ReadDir(filepath.Dir(exe))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), filepath.Base(exe)+".old-") {
			_ = os.Remove(filepath.Join(filepath.Dir(exe), e.Name())) // one that still runs is gone next time
		}
	}
}

const (
	// checkEvery is how often News asks.
	checkEvery = 24 * time.Hour
	// newsWait is enough for a company's proxy: a PAC file to load, a login.
	newsWait = 5 * time.Second
)

// News is the newer release when it is time to say so, at most once a day, else
// "". A network that does not answer costs one command a day newsWait.
func News(current string) string {
	if !Released(current) {
		return ""
	}
	file := filepath.Join(paths.AppDataDir(), "cli-update-check.json")
	var last struct {
		CheckedAt time.Time `json:"checked_at"`
	}
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &last)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	now := time.Now()
	if age := now.Sub(last.CheckedAt); age >= 0 && age < checkEvery {
		return ""
	}
	last.CheckedAt = now.UTC()
	b, _ := json.Marshal(last)
	// First, and not without: it would ask after every command.
	if cmp.Or(paths.MkdirAll(filepath.Dir(file)), atomicfile.WriteFile(file, b, 0o644)) != nil {
		return ""
	}
	// Not a context alone: finding the proxy, by a PAC file say, does not heed one.
	found := make(chan string, 1)
	go func() {
		latest, _ := Latest(context.Background())
		found <- latest
	}()
	select {
	case latest := <-found:
		if Newer(latest, current) {
			return latest
		}
	case <-time.After(newsWait):
	}
	return ""
}
