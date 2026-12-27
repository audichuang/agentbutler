package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/selfupdate"
)

// The release the tests offer is this test program under another name: it has to
// start on every system.
func init() {
	if v := os.Getenv("FAKE_AGENTBUTLER"); v != "" && len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("agentbutler " + v)
		os.Exit(0)
	}
}

type releases struct {
	exe    string // the installed program
	asked  atomic.Int32
	spoilt atomic.Bool // the archive is not the one SHA256SUMS lists
	down   atomic.Bool
}

// published has version 9.0.0 out and 1.0.0 installed.
func published(t *testing.T) *releases {
	t.Helper()
	isolate(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	name := map[string]string{
		"darwin": "agentbutler-" + arch + "-apple-darwin.tar.gz", "linux": "agentbutler-" + arch + "-unknown-linux-gnu.tar.gz",
		"windows": "agentbutler-" + arch + "-pc-windows-msvc.zip",
	}[runtime.GOOS]
	var archive bytes.Buffer
	if runtime.GOOS == "windows" {
		z := zip.NewWriter(&archive)
		w, _ := z.CreateHeader(&zip.FileHeader{Name: "agentbutler.exe"})
		_, _ = w.Write(program)
		z.Close()
	} else {
		gz, _ := gzip.NewWriterLevel(&archive, gzip.NoCompression)
		w := tar.NewWriter(gz)
		_ = w.WriteHeader(&tar.Header{Name: "agentbutler", Mode: 0o755, Size: int64(len(program))})
		_, _ = w.Write(program)
		w.Close()
		gz.Close()
	}
	r := &releases{exe: filepath.Join(t.TempDir(), "agentbutler")}
	if runtime.GOOS == "windows" {
		r.exe += ".exe"
	}
	put(t, r.exe, "the old program")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch {
		case r.down.Load():
			w.WriteHeader(http.StatusBadGateway)
		case q.URL.Path == "/releases/latest":
			r.asked.Add(1)
			w.Header().Set("Location", "/releases/tag/v9.0.0")
			w.WriteHeader(http.StatusFound)
		case q.URL.Path == "/releases/download/v9.0.0/SHA256SUMS":
			fmt.Fprintf(w, "%x  other.zip\n%x  %s\n", sha256.Sum256(nil), sha256.Sum256(archive.Bytes()), name)
		case q.URL.Path == "/releases/download/v9.0.0/"+name:
			_, _ = w.Write(archive.Bytes())
			if r.spoilt.Load() {
				_, _ = w.Write([]byte("x"))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	wasURL, wasExe, wasVersion := selfupdate.Releases, executable, Version
	selfupdate.Releases, Version = server.URL+"/releases", "1.0.0"
	executable = func() (string, error) { return r.exe, nil }
	t.Cleanup(func() { selfupdate.Releases, executable, Version = wasURL, wasExe, wasVersion })
	t.Setenv("FAKE_AGENTBUTLER", "9.0.0")
	return r
}

func (r *releases) old(t *testing.T) bool {
	t.Helper()
	b, err := os.ReadFile(r.exe)
	if err != nil {
		t.Fatal(err)
	}
	return string(b) == "the old program"
}

// From the hint, by the command it prints, to the new program.
func TestANewReleaseIsHintedAndInstalled(t *testing.T) {
	r := published(t)
	onTerminal(t)
	hint := hinted(t, 0, "agents", "list")
	if !strings.Contains(hint, "9.0.0") {
		t.Fatalf("no word of the release: %q", hint)
	}
	if again := hinted(t, 0, "agents", "list"); strings.Contains(again, "9.0.0") || r.asked.Load() != 1 {
		t.Errorf("said twice in a day, or asked %d times: %q", r.asked.Load(), again)
	}
	command := commandLine.FindStringSubmatch(hint)[1]
	code, stdout, stderr := runCLI(strings.Fields(command)[1:]...)
	if code != 0 || stdout != "updated agentbutler 1.0.0 to 9.0.0\n" || stderr != "" || r.old(t) {
		t.Fatalf("exit %d: %s%s", code, stdout, stderr)
	}
	entries, _ := os.ReadDir(filepath.Dir(r.exe))
	want := 1
	if runtime.GOOS == "windows" {
		want = 2 // the old one, which would still run
	}
	if len(entries) != want {
		t.Errorf("left beside it: %v", entries)
	}
	selfupdate.Clean(r.exe)
	if entries, _ = os.ReadDir(filepath.Dir(r.exe)); len(entries) != 1 {
		t.Errorf("left after the next one: %v", entries)
	}
	Version = "9.0.0"
	if _, stdout, _ := runCLI("self-update", "--json"); !strings.Contains(stdout, `"update_available": false`) {
		t.Errorf("not up to date: %s", stdout)
	}
}

func TestSelfUpdateChangesNothing(t *testing.T) {
	r := published(t)
	refused := func(want string, args ...string) {
		t.Helper()
		code, stdout, stderr := runCLI(append([]string{"self-update"}, args...)...)
		if (code == 0) != (len(args) > 0) || !strings.Contains(stdout+stderr, want) || !r.old(t) {
			t.Errorf("%v: exit %d, want %q: %s%s", args, code, want, stdout, stderr)
		}
	}
	refused("version 9.0.0 is out, this is 1.0.0", "--check")
	r.spoilt.Store(true)
	refused("does not match its checksum")
	r.spoilt.Store(false)
	t.Setenv("FAKE_AGENTBUTLER", "8.0.0")
	refused("not agentbutler 9.0.0")
	r.down.Store(true)
	refused("could not ask for the newest release")
	r.down.Store(false)
	r.exe = filepath.Join(t.TempDir(), "Cellar", "agentbutler", "1.0.0", "bin", "agentbutler")
	mkdir(t, filepath.Dir(r.exe))
	put(t, r.exe, "the old program")
	refused("brew upgrade audichuang/tap/agentbutler")
	refused("brew upgrade audichuang/tap/agentbutler", "--check")
	if runtime.GOOS == "windows" { // the setup of the desktop app is Windows' alone
		app := t.TempDir()
		r.exe = filepath.Join(app, "bin", "agentbutler.exe")
		mkdir(t, filepath.Dir(r.exe))
		for _, file := range []string{r.exe, filepath.Join(app, "AgentButler.exe"), filepath.Join(app, "uninstall.exe")} {
			put(t, file, "the old program")
		}
		refused("comes with the desktop app")
	}
	Version = "dev"
	refused("build from source")
}

func TestTheNullDeviceIsNoTerminal(t *testing.T) {
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if isTerminal(null) {
		t.Error("a script that drops stderr is asked for updates")
	}
}

// A network without an answer costs nobody the command, nor an error.
func TestNoHintWithoutAnAnswer(t *testing.T) {
	r := published(t)
	onTerminal(t)
	r.down.Store(true)
	if hint := hinted(t, 0, "agents", "list"); hint != "" {
		t.Errorf("hints %q", hint)
	}
	t.Setenv("AGHUB_NO_HINTS", "1")
	t.Setenv("AGHUB_DATA_DIR", t.TempDir())
	r.down.Store(false)
	if hinted(t, 0, "agents", "list"); r.asked.Load() != 0 {
		t.Error("asked although hints are off")
	}
}
