package keyring_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/audichuang/agentbutler/go/internal/keyring"
)

// These tests write to the OS keyring. ci/native-keyring.sh runs them on
// throwaway runners; they must never run on a developer's machine.
func native(t *testing.T) {
	t.Helper()
	if os.Getenv("AGHUB_TEST_NATIVE_KEYRING") != "1" {
		t.Skip("set by ci/native-keyring.sh only")
	}
	if os.Getenv("CI") == "" {
		t.Fatal("refusing to touch a real keyring: CI is not set")
	}
	disallowPrompts(t)
}

// The API keys of Rust's providers, the one thing its CLI keeps in a keyring. This
// build has no such command: here they only stand for an item that Rust writes.
const service = "aghub.inference_provider"

func account(id string) string { return "provider:" + id + ":api_key" }

func openRing(t *testing.T) keyring.Keyring {
	t.Helper()
	ring, err := keyring.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ring.Close)
	return ring
}

func TestNativeRoundTrip(t *testing.T) {
	native(t)
	ring := openRing(t)
	user := account("go-roundtrip")
	if _, err := ring.Get(service, user); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("get of a missing item: %v", err)
	}
	for _, secret := range []string{"first", "second 金鑰 🚀"} {
		if err := ring.Set(service, user, secret); err != nil {
			t.Fatal(err)
		}
		if got, err := ring.Get(service, user); err != nil || got != secret {
			t.Fatalf("get = %q %v, want %q", got, err, secret)
		}
	}
	if err := ring.Delete(service, user); err != nil {
		t.Fatal(err)
	}
	if err := ring.Delete(service, user); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

type cli struct {
	t       *testing.T
	dataDir string
}

func rust(t *testing.T) cli {
	t.Helper()
	if os.Getenv("AGHUB_ORACLE") == "" {
		t.Fatal("AGHUB_ORACLE is not set")
	}
	return cli{t, t.TempDir()}
}

// run fails rather than hangs if a keyring prompt ever appears.
func (c cli) run(env []string, args ...string) string {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Getenv("AGHUB_ORACLE"), args...)
	cmd.Env = append(append(os.Environ(), "AGHUB_DATA_DIR="+c.dataDir), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		c.t.Fatalf("oracle %v: %v: %s", args, err, out)
	}
	return string(out)
}

// add has the oracle create a provider, and its keyring item.
func (c cli) add(name, key string) string {
	c.t.Helper()
	out := c.run([]string{"AGHUB_INFERENCE_API_KEY=" + key},
		"inference", "add", "--latin-name", name, "--display-name", name, "--format", "anthropic", "--api-base-url", "u", "--json")
	var provider struct{ ID string }
	if err := json.Unmarshal([]byte(out), &provider); err != nil || provider.ID == "" {
		c.t.Fatal(err, out)
	}
	cleanup(c.t, provider.ID)
	return provider.ID
}

func cleanup(t *testing.T, id string) {
	ring := openRing(t)
	t.Cleanup(func() { ring.Delete(service, account(id)) })
}

// Both directions on Linux and Windows. macOS asks the user before one program
// reads another's item, so it has its own test.
func TestNativeSharedWithRust(t *testing.T) {
	native(t)
	if runtime.GOOS == "darwin" {
		t.Skip("see TestNativeSharedWithRustMacOS")
	}
	oracle, ring := rust(t), openRing(t)
	read := func(id string) string {
		t.Helper()
		key, err := ring.Get(service, account(id))
		if err != nil {
			t.Fatalf("read %s: %v", id, err)
		}
		return key
	}
	write := func(id, key string) {
		t.Helper()
		if err := ring.Set(service, account(id), key); err != nil {
			t.Fatal(err)
		}
	}

	const secret = "sk-rust-金鑰-🚀-0123456789"
	id := oracle.add("fromrust", secret)
	if got := read(id); got != secret {
		t.Fatalf("Go read %q of the oracle's key", got)
	}

	// An item Go creates, for a provider the oracle knows.
	ours := oracle.add("fromgo", "placeholder")
	if err := ring.Delete(service, account(ours)); err != nil {
		t.Fatal(err)
	}
	if got := oracle.run(nil, "inference", "key", ours); !strings.Contains(got, "stored=false") {
		t.Fatalf("the oracle still finds the deleted key: %s", got)
	}
	write(ours, secret)
	if got := oracle.run(nil, "inference", "key", ours); !strings.Contains(got, "stored=true") {
		t.Fatalf("the oracle does not read Go's key: %s", got)
	}
	sameLayout(t, id, ours)

	// The oracle overwrites the item Go created, not a second one.
	oracle.run(nil, "inference", "update", ours, "--api-key", "replaced-by-rust")
	if got := read(ours); got != "replaced-by-rust" {
		t.Fatalf("after the oracle's update Go reads %q", got)
	}
	write(id, "replaced-by-go")
	oracle.run(nil, "inference", "update", id, "--api-key", "rust-again")
	if got := read(id); got != "rust-again" {
		t.Fatalf("Go reads %q", got)
	}
}
