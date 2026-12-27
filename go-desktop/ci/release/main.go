// Command release makes the desktop app's part of a release for the system it runs
// on, from the tag's version, into -out:
//
//	go run ./ci/release -version "$TAG" -out dist
//
//	macOS    AgentButler.app, AgentButler_<version>_aarch64.app.tar.gz and .dmg
//	Windows  AgentButler_<version>_x64-setup.exe, AgentButler_<version>_x64-portable.zip
//	Linux    AgentButler_<version>_amd64.AppImage and .deb, AgentButler_<version>_x86_64.rpm
//	all      latest-<system>.json, this system's part of latest.json
//
// With -finish it builds nothing: it signs what all the systems left in -out,
// writes the one latest.json and adds the names without a version that the README
// links to. README.md has the way from a commit to a release.
//
// Secrets come from the environment and are optional: TAURI_SIGNING_PRIVATE_KEY (and _PASSWORD) signs the updates,
// without which there is no feed; APPLE_SIGNING_IDENTITY, a certificate in the
// keychain, signs the app, which is else signed ad hoc; NOTARIZE=1 has Apple
// notarize it, with the credentials "notarytool store-credentials aghub-release"
// keeps.
package main

import (
	"archive/zip"
	"cmp"
	"compress/flate"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "embed"
)

//go:embed installer.nsi
var installer []byte

const (
	name       = "AgentButler"
	identifier = "com.audichuang.agentbutler"
	publisher  = "audichuang"         // the key of the installed location is under it
	shipped    = "go-desktop/shipped" // what installed apps already know
	tauriCLI   = "@tauri-apps/cli@2.12.4"
)

func main() {
	log.SetFlags(0)
	version := flag.String("version", "", "version of the release, a leading v is dropped")
	out := flag.String("out", "dist", "directory for the artifacts")
	config := flag.String("config", "", "JSON file laid over shipped/updater.json, for tests")
	base := flag.String("url", "https://github.com/audichuang/agentbutler/releases/download/v{version}", "where the artifacts will be served")
	last := flag.Bool("finish", false, "sign what every system built and write latest.json")
	flag.Parse()
	v := strings.TrimPrefix(*version, "v")
	if v == "" {
		log.Fatal("release: -version is missing")
	}
	*base = strings.ReplaceAll(*base, "{version}", v)
	var err error
	if *last {
		err = finish(*out, v, *base)
	} else {
		err = release(v, *out, *config, *base)
	}
	if err != nil {
		log.Fatal("release: ", err)
	}
}

func release(version, out, config, base string) error {
	root, err := output(exec.Command("git", "rev-parse", "--show-toplevel"))
	if err != nil {
		return err
	}
	root = filepath.FromSlash(root)
	if out, err = filepath.Abs(out); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(out, ".work-") // on the volume of out, for the renames
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	key, endpoint, err := updaterSettings(filepath.Join(root, shipped, "updater.json"), config)
	if err != nil {
		return err
	}
	if err := build(root, work, version, key, endpoint); err != nil {
		return err
	}
	switch runtime.GOOS {
	case "darwin":
		err = packMac(filepath.Join(work, "darwin-arm64"), out, version)
	case "windows":
		err = packWindows(root, filepath.Join(work, "windows-amd64"), out, version)
	default:
		err = packLinux(filepath.Join(work, "linux-amd64"), out, version)
	}
	if err != nil {
		return err
	}
	if os.Getenv("TAURI_SIGNING_PRIVATE_KEY") == "" {
		log.Print("TAURI_SIGNING_PRIVATE_KEY is not set: the update is not signed and gets no feed")
		return nil
	}
	return writeFeed(out, "latest-"+runtime.GOOS+".json", version, base)
}

// finish turns what the systems built into the files of the release.
func finish(out, version, base string) error {
	for file, plain := range map[string]string{
		name + "_" + version + "_aarch64.dmg":   name + "_aarch64.dmg",
		name + "_" + version + "_x64-setup.exe": name + "_x64-setup.exe",
	} {
		b, err := os.ReadFile(filepath.Join(out, file))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, plain), b, 0o755); err != nil {
			return err
		}
	}
	return writeFeed(out, "latest.json", version, base)
}

// updates are the artifacts that installed apps fetch, and the name the feed has
// each under. The app does not update itself on Linux.
func updates(version string) [][2]string {
	return [][2]string{
		{name + "_" + version + "_aarch64.app.tar.gz", "darwin-aarch64"},
		{name + "_" + version + "_x64-setup.exe", "windows-x86_64"},
	}
}

// updaterSettings reads the public key and the feed's address.
func updaterSettings(files ...string) (key, endpoint string, err error) {
	for _, file := range files {
		if file == "" {
			continue
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return "", "", err
		}
		var c struct {
			Plugins struct {
				Updater struct {
					Pubkey    string
					Endpoints []string
				}
			}
		}
		if err := json.Unmarshal(b, &c); err != nil {
			return "", "", fmt.Errorf("%s: %w", file, err)
		}
		key = cmp.Or(c.Plugins.Updater.Pubkey, key)
		if e := c.Plugins.Updater.Endpoints; len(e) > 0 {
			endpoint = e[0]
		}
	}
	if key == "" || endpoint == "" {
		return "", "", errors.New("shipped/updater.json names no updater key or endpoint")
	}
	return key, endpoint, nil
}

// build runs mygo build into work.
func build(root, work, version, key, endpoint string) error {
	desktop := filepath.Join(root, "go-desktop")
	find := exec.Command("go", "run", "./ci/overlay")
	find.Dir = filepath.Join(root, "go")
	overlay, err := output(find)
	if err != nil {
		return err
	}
	defer os.RemoveAll(filepath.Dir(overlay))
	platform := map[string]string{"darwin": "darwin/arm64", "windows": "windows/amd64", "linux": "linux/amd64"}[runtime.GOOS]
	list := exec.Command("go", "list", "-m", "-f", "{{.Version}}", "github.com/egoist/mygo")
	list.Dir = desktop
	mygo, err := output(list)
	if err != nil {
		return err
	}
	// Keep the config at the same depth for its relative paths. MyGo packs
	// resources before signing the bundle and creating the disk image.
	project, err := os.MkdirTemp(filepath.Join(desktop, "ci"), ".release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(project)
	config, err := os.ReadFile(filepath.Join(desktop, "ci/release/mygo.json"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(project, "mygo.json"), config, 0o644); err != nil {
		return err
	}
	cli := filepath.Join(project, "resources", "bin", "agentbutler")
	if runtime.GOOS == "windows" {
		cli = filepath.Join(work, "cli", "agentbutler.exe")
	}
	const flags = "-s -w -X github.com/audichuang/agentbutler/go/internal/selfupdate.bundled=yes -X github.com/audichuang/agentbutler/go/internal/cli.Version="
	buildCLI := exec.Command("go", "build", "-trimpath", "-overlay", overlay, "-ldflags", flags+version, "-o", cli, "./cmd/agentbutler")
	buildCLI.Dir = filepath.Join(root, "go")
	buildCLI.Env = append(os.Environ(), "CGO_ENABLED=0", "GOARCH="+strings.Split(platform, "/")[1])
	if err := run(buildCLI); err != nil {
		return err
	}
	args := []string{"run", "github.com/egoist/mygo/cmd/mygo@" + mygo, "build", "-platform", platform, "-version", version, "-o", work}
	if identity := os.Getenv("APPLE_SIGNING_IDENTITY"); identity != "" {
		args = append(args, "-sign", identity)
	}
	if os.Getenv("NOTARIZE") == "" {
		args = append(args, "-skip-notarize")
	}
	// MyGo's own Windows installer is not used: it does not take the updater's
	// arguments, nor bring the CLI. Building it fetches NSIS, though.
	cmd := exec.Command("go", append(args, project)...)
	cmd.Dir = desktop
	const module = "github.com/audichuang/agentbutler/go-desktop/internal/"
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=-overlay="+overlay,
		"MYGO_LDFLAGS=-X "+module+"platform.name="+name+" -X "+module+"platform.remoteVersion="+version+" -X "+module+"updater.publicKey="+key+" -X "+module+"updater.endpoint="+endpoint)
	return run(cmd)
}

// move puts the one file in dir that matches pattern at to.
func move(dir, pattern, to string) error {
	found, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil || len(found) != 1 {
		return fmt.Errorf("mygo build made %d %s: %v", len(found), pattern, err)
	}
	return os.Rename(found[0], to)
}

func packLinux(work, out, version string) error {
	return errors.Join(
		move(work, "*.AppImage", filepath.Join(out, name+"_"+version+"_amd64.AppImage")),
		move(work, "*.deb", filepath.Join(out, name+"_"+version+"_amd64.deb")),
		move(work, "*.rpm", filepath.Join(out, name+"_"+version+"_x86_64.rpm")))
}

func packMac(work, out, version string) error {
	bundle := filepath.Join(out, name+".app")
	if err := os.RemoveAll(bundle); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(work, name+".app"), bundle); err != nil {
		return err
	}
	if err := move(work, "*.dmg", filepath.Join(out, name+"_"+version+"_aarch64.dmg")); err != nil {
		return err
	}
	tar := exec.Command("/usr/bin/tar", "-czf", filepath.Join(out, name+"_"+version+"_aarch64.app.tar.gz"), "-C", out, name+".app")
	tar.Env = append(os.Environ(), "COPYFILE_DISABLE=1") // no ._ files, which would break the signature
	return run(tar)
}

func packWindows(root, work, out, version string) error {
	exe := filepath.Join(work, name+".exe")
	stem := filepath.Join(out, name+"_"+version+"_x64")
	cli := filepath.Join(work, "..", "cli", "agentbutler.exe")
	if err := portable(exe, cli, stem+"-portable.zip"); err != nil {
		return err
	}
	nsis, err := makensis()
	if err != nil {
		return err
	}
	script := filepath.Join(work, "installer.nsi")
	if err := os.WriteFile(script, installer, 0o644); err != nil {
		return err
	}
	numbers, _, _ := strings.Cut(version, "-")
	return run(exec.Command(nsis, "-V2", "-WX", "-INPUTCHARSET", "UTF8",
		"-DVERSION="+version, "-DFILEVERSION="+numbers+".0", "-DPUBLISHER="+publisher, "-DIDENTIFIER="+identifier,
		"-DEXE="+exe, "-DCLI="+cli, "-DICON="+filepath.Join(root, shipped, "icon.ico"), "-DOUT="+stem+"-setup.exe", script))
}

func portable(exe, cli, file string) error {
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	defer f.Close()
	z := zip.NewWriter(f)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestCompression) })
	add := func(path, name string) error {
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		info, err := in.Stat()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name, header.Method = name, zip.Deflate
		w, err := z.CreateHeader(header)
		if err == nil {
			_, err = io.Copy(w, in)
		}
		return err
	}
	return errors.Join(add(exe, "AgentButler.exe"), add(cli, "bin/agentbutler.exe"), z.Close(), f.Close())
}

// makensis is the installed one, else what MyGo fetched.
func makensis() (string, error) {
	if p, err := exec.LookPath("makensis"); err == nil {
		return p, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	places, _ := filepath.Glob(filepath.Join(cache, "mygo", "nsis-*", "makensis.exe"))
	for _, p := range append(places, filepath.Join(os.Getenv("ProgramFiles(x86)"), "NSIS", "makensis.exe")) {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("makensis not found")
}

// writeFeed signs the updates in out and describes them in feed.
func writeFeed(out, feed, version, base string) error {
	type artifact struct {
		Signature string `json:"signature"`
		URL       string `json:"url"`
	}
	platforms := map[string]artifact{}
	for _, u := range updates(version) {
		file, key := u[0], u[1]
		path := filepath.Join(out, file)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			continue // another system's
		}
		sign := []string{tauriCLI, "signer", "sign", "--app-version", version}
		if os.Getenv("TAURI_SIGNING_PRIVATE_KEY_PASSWORD") == "" {
			sign = append(sign, "--password=") // or it asks for one
		}
		if err := run(exec.Command("bunx", append(sign, path)...)); err != nil {
			return err
		}
		signature, err := os.ReadFile(path + ".sig")
		if err != nil {
			return err
		}
		platforms[key] = artifact{strings.TrimSpace(string(signature)), base + "/" + file}
	}
	b, err := json.MarshalIndent(map[string]any{
		"version": version, "notes": "", "pub_date": time.Now().UTC().Format(time.RFC3339), "platforms": platforms,
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, feed), append(b, '\n'), 0o644)
}

func output(cmd *exec.Cmd) (string, error) {
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	return strings.TrimSpace(string(b)), err
}

func run(cmd *exec.Cmd) error {
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(cmd.Path), err)
	}
	return nil
}
