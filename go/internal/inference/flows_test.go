package inference

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/audichuang/agentbutler/go/internal/skill/lock"
)

func isolateInferenceEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, ".local", "state"))
	t.Setenv("CODEX_HOME", filepath.Join(dir, ".codex"))
	return dir
}

func readIfPresent(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBindFlowsReadUnderLock(t *testing.T) {
	const (
		oldKey = "sk-flow-old-111111"
		newKey = "sk-flow-new-222222"
	)

	for _, agent := range []string{"opencode", "codex", "claude"} {
		for _, action := range []string{"rekey", "delete"} {
			t.Run(agent+"/"+action, func(t *testing.T) {
				dir := isolateInferenceEnv(t)
				s, _ := storeAt(dir)
				p := must[Provider](t)(s.Create(Input{
					LatinName: "acme", DisplayName: "Acme", Format: OpenAIResponses,
					APIBaseURL: "https://a.example/v1", APIKey: oldKey, Models: []string{"m1"},
				}))
				oc := must[OpenCode](t)(GlobalOpenCode())
				cx := must[Codex](t)(GlobalCodex())
				cl := must[Claude](t)(GlobalClaude())

				held, err := lock.AcquireConfig("test-flow-lock", "")
				noError(t, err)

				errCh := make(chan error, 1)
				go func() {
					var bindErr error
					switch agent {
					case "opencode":
						_, _, bindErr = oc.BindProvider(s, p.ID)
					case "codex":
						_, _, bindErr = cx.BindAndActivate(s, p.ID)
					case "claude":
						_, _, bindErr = cl.BindAndActivate(s, p.ID)
					}
					errCh <- bindErr
				}()

				time.Sleep(40 * time.Millisecond)
				if action == "rekey" {
					noError(t, s.SetAPIKey(p.ID, newKey))
				} else {
					_, err := DeleteProviderCascade(s, p.ID)
					noError(t, err)
				}
				held.Release()

				bindErr := <-errCh
				files := readIfPresent(t, oc.ConfigPath) + readIfPresent(t, oc.AuthPath) +
					readIfPresent(t, cx.ConfigPath) + readIfPresent(t, cl.ConfigPath)

				if action == "rekey" {
					noError(t, bindErr)
					if strings.Contains(files, oldKey) {
						t.Fatal("agent config contains stale API key")
					}
					if !strings.Contains(files, newKey) {
						t.Fatal("agent config missing updated API key")
					}
				} else {
					if bindErr == nil || KindOf(bindErr) != KindNotFound {
						t.Fatalf("bind after delete: err = %v, want KindNotFound", bindErr)
					}
					if strings.Contains(files, oldKey) || strings.Contains(files, "acme") || strings.Contains(files, "a.example") {
						t.Fatal("deleted provider left orphan entry or key in agent config")
					}
				}
			})
		}
	}
}

func TestBindFlowsMissingKeyWritesNothing(t *testing.T) {
	dir := isolateInferenceEnv(t)
	s, _ := storeAt(dir)
	p := must[Provider](t)(s.Create(Input{
		LatinName: "acme", DisplayName: "Acme", Format: OpenAIResponses,
		APIBaseURL: "https://a.example/v1", APIKey: "sk-temp-123456", Models: []string{"m1"},
	}))
	noError(t, s.DeleteAPIKey(p.ID))

	oc := must[OpenCode](t)(GlobalOpenCode())
	cx := must[Codex](t)(GlobalCodex())
	cl := must[Claude](t)(GlobalClaude())

	for name, run := range map[string]func() (Provider, error){
		"opencode": func() (Provider, error) { _, got, err := oc.BindProvider(s, p.ID); return got, err },
		"codex":    func() (Provider, error) { _, got, err := cx.BindAndActivate(s, p.ID); return got, err },
		"claude":   func() (Provider, error) { _, got, err := cl.BindAndActivate(s, p.ID); return got, err },
	} {
		got, err := run()
		if !errors.Is(err, ErrNoStoredKey) || got.DisplayName != "Acme" {
			t.Errorf("%s: got (%q, %v), want (Acme, ErrNoStoredKey)", name, got.DisplayName, err)
		}
	}
	for _, path := range []string{oc.ConfigPath, oc.AuthPath, cx.ConfigPath, cl.ConfigPath} {
		if readIfPresent(t, path) != "" {
			t.Errorf("missing key still wrote %s", filepath.Base(path))
		}
	}
}

func TestClaudeBindRollsBackRowWhenWriteFails(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file modes")
	}
	dir := isolateInferenceEnv(t)
	s, _ := storeAt(dir)
	p := must[Provider](t)(s.Create(Input{
		LatinName: "acme", DisplayName: "Acme", Format: Anthropic,
		APIBaseURL: "https://a.example", APIKey: "sk-claude-123456", Models: []string{"m1"},
	}))
	cl := Claude{filepath.Join(dir, "settings.json")}
	put(t, cl.ConfigPath, `{}`)
	noError(t, os.Chmod(cl.ConfigPath, 0o400))
	t.Cleanup(func() { os.Chmod(cl.ConfigPath, 0o600) })
	if file, err := os.OpenFile(cl.ConfigPath, os.O_WRONLY, 0); err == nil {
		file.Close()
		t.Skip("this user ignores file modes")
	}

	if _, _, err := cl.BindAndActivate(s, p.ID); err == nil {
		t.Fatal("expected write failure")
	}
	if rows := must[[]Binding](t)(s.Bindings(claudeID)); len(rows) != 0 {
		t.Fatalf("orphan binding left after failed write: %d", len(rows))
	}
}

func TestDeleteProviderCascadeReadsFreshProviderUnderLock(t *testing.T) {
	const (
		oldKey = "sk-cascade-old-111"
		newKey = "sk-cascade-new-222"
	)
	dir := isolateInferenceEnv(t)
	s, _ := storeAt(dir)
	p := must[Provider](t)(s.Create(Input{
		LatinName: "acme", DisplayName: "Acme", Format: OpenAIResponses,
		APIBaseURL: "https://old.example/v1", APIKey: oldKey, Models: []string{"m1"},
	}))
	oc := must[OpenCode](t)(GlobalOpenCode())

	held, err := lock.AcquireConfig("test-cascade-lock", "")
	noError(t, err)

	errCh := make(chan error, 1)
	go func() {
		_, delErr := DeleteProviderCascade(s, p.ID)
		errCh <- delErr
	}()

	time.Sleep(40 * time.Millisecond)
	newURL := "https://new.example/v1"
	newKeyCopy := newKey
	_, err = s.Update(p.ID, Patch{APIBaseURL: &newURL, APIKey: &newKeyCopy})
	noError(t, err)
	_, _, err = oc.BindProvider(s, p.ID)
	noError(t, err)
	held.Release()

	noError(t, <-errCh)
	if left := must[AgentState](t)(oc.LoadProviders()).Providers; len(left) != 0 {
		t.Fatalf("stale cascade snapshot missed updated OpenCode entry: %d left", len(left))
	}
	if strings.Contains(readIfPresent(t, oc.AuthPath), newKey) {
		t.Fatal("updated key stayed in OpenCode auth.json after cascade delete")
	}
}
