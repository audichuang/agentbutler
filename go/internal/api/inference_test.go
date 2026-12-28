package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/audichuang/agentbutler/go/internal/inference"
	"github.com/audichuang/agentbutler/go/internal/keyring"
	"github.com/audichuang/agentbutler/go/internal/skill/lock"
)

// The routes that need a key, which no release build of Rust can be run against
// without the machine's keyring. The statuses and bodies are routes/inference.rs.

// expect runs one request and checks the status and that the body holds every
// part of want.
func expect(t *testing.T, s *server, method, path, body string, status int, want ...string) string {
	t.Helper()
	code, got := call(s, method, path, body)
	if code != status {
		t.Fatalf("%s %s: %d %s, want %d", method, path, code, got, status)
	}
	for _, part := range want {
		if !strings.Contains(got, part) {
			t.Errorf("%s %s: %s\nlacks %s", method, path, got, part)
		}
	}
	return got
}

// idIn is the first "id" of a body.
func idIn(body string) string {
	_, rest, _ := strings.Cut(body, `"id":"`)
	id, _, _ := strings.Cut(rest, `"`)
	return id
}

const newProvider = `{"latin_name":"acme","display_name":"Acme","format":"openai_responses",` +
	`"api_base_url":"https://a.example/v1","api_key":"sk-first-123456789","models":["m1","m2"]}`

func homeFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), path))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func TestProviderKeyLifecycle(t *testing.T) {
	ring := &fakeRing{entries: map[string]string{}}
	s, log := testServer(t, ring)

	answer := expect(t, s, "POST", "/inference/providers", newProvider, http.StatusCreated, `"masked_api_key":"sk-`)
	if strings.Contains(answer, "sk-first-123456789") {
		t.Fatal("the answer carries the key: ", answer)
	}
	id := idIn(answer)
	expect(t, s, "GET", "/inference/providers/acme/password", "", 200, `{"latin_name":"acme","api_key":"sk-first-123456789"}`)
	expect(t, s, "PUT", "/inference/providers/acme", `{"api_key":"sk-second-987654321"}`, 200)
	expect(t, s, "GET", "/inference/providers/acme/password", "", 200, "sk-second-987654321")

	agent := `{"inference_provider_id":"` + id + `"}`
	matched := `"matched_inference_provider":{"id":"` + id + `","latin_name":"acme","display_name":"Acme","model_count":2}`

	// Claude: bound and active, rekeyed, re-synced to the new first model.
	binding := idIn(expect(t, s, "POST", "/inference/agents/claude/providers", agent, http.StatusCreated, matched))
	claude := "/inference/agents/claude/providers/" + binding
	expect(t, s, "GET", "/inference/agents/claude/state", "", 200, `"active_provider_id":"`+binding+`"`, matched)
	expect(t, s, "PUT", claude, `{"api_key":"sk-third-111111111"}`, 200, `"active_provider_id":"`+binding+`"`)
	if got := homeFile(t, ".claude/settings.json"); !strings.Contains(got, "sk-third-111111111") || !strings.Contains(got, `"m1"`) {
		t.Fatal("settings.json after rekey: ", got)
	}
	expect(t, s, "PUT", "/inference/providers/acme", `{"models":["m9"]}`, 200)
	matched = strings.Replace(matched, `"model_count":2`, `"model_count":1`, 1)
	expect(t, s, "POST", claude+"/sync", "", 200, matched)
	if got := homeFile(t, ".claude/settings.json"); !strings.Contains(got, `"m9"`) {
		t.Fatal("settings.json after sync: ", got)
	}

	// Codex and OpenCode: written, listed as matched, re-synced.
	codex := idIn(expect(t, s, "POST", "/inference/agents/codex/providers", agent, http.StatusCreated, matched))
	expect(t, s, "GET", "/inference/agents/codex/providers", "", 200, matched)
	expect(t, s, "GET", "/inference/agents/codex/state", "", 200, `"selected_provider_id":"`+codex+`"`, matched)
	expect(t, s, "POST", "/inference/agents/codex/providers/"+codex+"/sync", "", 200, matched)
	openCode := idIn(expect(t, s, "POST", "/inference/agents/opencode/providers", agent, http.StatusCreated, `"matched_inference_provider":null`))
	expect(t, s, "GET", "/inference/agents/opencode/providers", "", 200, matched)
	expect(t, s, "POST", "/inference/agents/opencode/providers/"+openCode+"/sync", "", 200, matched)

	if got := homeFile(t, "opencode/opencode.json"); got == "" {
		t.Fatal("no OpenCode config was written")
	}

	// A provider whose key is gone.
	saved := ring.entries["provider:"+id+":api_key"]
	delete(ring.entries, "provider:"+id+":api_key")
	missing := "inference provider 'Acme' has no stored API key"
	expect(t, s, "POST", "/inference/agents/claude/providers", agent, 422, `"code":"MISSING_CREDENTIAL"`, missing)
	expect(t, s, "GET", "/inference/providers/acme/password", "", 404, `"code":"RESOURCE_NOT_FOUND"`, missing)
	ring.entries["provider:"+id+":api_key"] = saved

	// An unreachable keyring leaves every file and row as it was.
	before := homeFile(t, ".claude/settings.json") + homeFile(t, ".codex/config.toml") + homeFile(t, "opencode/opencode.json")
	ring.fail = &keyring.Error{Unavailable: true}
	expect(t, s, "DELETE", "/inference/providers/acme", "", 503, `"code":"KEYCHAIN_UNAVAILABLE"`)
	ring.fail = nil
	after := homeFile(t, ".claude/settings.json") + homeFile(t, ".codex/config.toml") + homeFile(t, "opencode/opencode.json")
	if before != after {
		t.Fatal("a refused delete changed an agent file")
	}
	expect(t, s, "GET", "/inference/providers", "", 200, id)

	expect(t, s, "DELETE", "/inference/providers/acme", "", http.StatusNoContent)
	expect(t, s, "GET", "/inference/providers", "", 200, "[]")
	if len(ring.entries) != 0 {
		t.Error("keys left in the keyring: ", len(ring.entries))
	}
	left := homeFile(t, ".claude/settings.json") + homeFile(t, ".codex/config.toml") +
		homeFile(t, "opencode/opencode.json") + homeFile(t, "opencode/auth.json")
	for _, key := range []string{"sk-first", "sk-second", "sk-third"} {
		if strings.Contains(left, key) {
			t.Error("a deleted provider's key is still in an agent file: ", key)
		}
		if strings.Contains(log.String(), key) {
			t.Error("a key is in the log: ", log.String())
		}
	}
}

// Rust drops the inline keys of the other OpenCode providers when it deletes
// one; issue #116 keeps them.
func TestDeleteOpenCodeKeepsOtherKeys(t *testing.T) {
	s, _ := testServer(t, nil)
	path := filepath.Join(os.Getenv("HOME"), "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	config := `{"provider":{"a":{"options":{"apiKey":"sk-keep-me"}},"b":{"options":{}}}}`
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	expect(t, s, "DELETE", "/inference/agents/opencode/providers/b", "", http.StatusNoContent)
	if got := homeFile(t, "opencode/opencode.json"); !strings.Contains(got, "sk-keep-me") {
		t.Fatal("the other provider's key is gone: ", got)
	}
}

// The vendored list is what presetsFrom makes of the catalog the Rust build
// ships, so a new catalog there fails here until it is regenerated:
// UPDATE_PRESETS=1 go test ./internal/api -run Vendored
func TestVendoredPresets(t *testing.T) {
	catalog, err := os.Open("../../../rust/crates/api/src/dto/data/models_dev_api.json")
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	presets, err := presetsFrom(catalog)
	if err != nil {
		t.Fatal(err)
	}
	want, err := encode(presets)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("UPDATE_PRESETS") != "" {
		var out bytes.Buffer
		zip, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
		zip.Write(want)
		zip.Close()
		if err := os.WriteFile("data/presets.json.gz", out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	unzip, err := gzip.NewReader(bytes.NewReader(vendoredPresets))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(unzip)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("data/presets.json.gz is stale (%d bytes, want %d): %v", len(got), len(want), err)
	}
}

func TestFetchedPresets(t *testing.T) {
	answer, status := "", http.StatusOK
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}))
	defer fake.Close()
	old := presetsURL
	presetsURL = fake.URL
	defer func() { presetsURL = old }()
	s, _ := testServer(t, nil)

	answer = `{"z":{"id":"openai","name":"openAI","npm":"@ai-sdk/openai","doc":"https://d","models":{"b":{},"a":{}}},` +
		`"a":{"id":"x","name":"Zed","npm":"@ai-sdk/openai-compatible","api":"https://x"},` +
		`"skipped":{"id":"y","name":"No address","npm":"@ai-sdk/openai-compatible"}}`
	expect(t, s, "GET", "/inference/presets", "", 200, `[{"id":"openai","name":"openAI","api_base_url":"https://api.openai.com/v1",`+
		`"format":"openai_responses","models":["a","b"],"logo":"openai","homepage":"https://d"},`+
		`{"id":"x","name":"Zed","api_base_url":"https://x","format":"openai_completions","models":[],"logo":"x"}]`)

	// Anything unusable is answered with the vendored list.
	for _, c := range []struct {
		answer string
		status int
	}{{"{}", 200}, {"nonsense", 200}, {answer, 500}} {
		answer, status = c.answer, c.status
		expect(t, s, "GET", "/inference/presets", "", 200, `{"id":"302ai",`)
	}
}

func TestBindWaitsForLock(t *testing.T) {
	const (
		oldKey = "sk-old-111111111"
		newKey = "sk-new-222222222"
	)
	agents := []struct {
		name  string
		path  string
		files []string
	}{
		{"opencode", "/inference/agents/opencode/providers", []string{"opencode/opencode.json", "opencode/auth.json"}},
		{"codex", "/inference/agents/codex/providers", []string{".codex/config.toml"}},
		{"claude", "/inference/agents/claude/providers", []string{".claude/settings.json"}},
	}

	ringReads := func(r *fakeRing) int {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.reads
	}
	readFiles := func(t *testing.T, paths []string) string {
		t.Helper()
		var b strings.Builder
		for _, p := range paths {
			b.WriteString(homeFile(t, p))
		}
		return b.String()
	}

	for _, ag := range agents {
		for _, action := range []string{"rekey", "delete"} {
			t.Run(ag.name+"/"+action, func(t *testing.T) {
				ring := &fakeRing{entries: map[string]string{}}
				s, log := testServer(t, ring)
				body := strings.Replace(newProvider, "sk-first-123456789", oldKey, 1)
				created := expect(t, s, "POST", "/inference/providers", body, http.StatusCreated)
				id := idIn(created)
				bindBody := `{"inference_provider_id":"` + id + `"}`

				held, err := lock.AcquireConfig("test-bind-race", "")
				if err != nil {
					t.Fatal(err)
				}
				beforeReads := ringReads(ring)
				type result struct {
					code int
					body string
				}
				done := make(chan result, 1)
				go func() {
					code, resp := call(s, "POST", ag.path, bindBody)
					done <- result{code, resp}
				}()

				// Give the bind goroutine time to reach the lock; with the lock held,
				// it must not read the keyring before acquiring the lock.
				deadline := time.Now().Add(80 * time.Millisecond)
				for time.Now().Before(deadline) {
					if ringReads(ring) > beforeReads {
						break
					}
					time.Sleep(5 * time.Millisecond)
				}
				if ringReads(ring) != beforeReads {
					held.Release()
					<-done
					t.Fatal("bind read the keyring before acquiring the mutation lock")
				}

				if action == "rekey" {
					expect(t, s, "PUT", "/inference/providers/acme", `{"api_key":"`+newKey+`"}`, http.StatusOK)
				} else {
					expect(t, s, "DELETE", "/inference/providers/acme", "", http.StatusNoContent)
				}
				held.Release()

				res := <-done
				contents := readFiles(t, ag.files)
				if strings.Contains(log.String(), oldKey) || strings.Contains(log.String(), newKey) {
					t.Fatal("a stored API key leaked into the server log")
				}
				if action == "rekey" {
					if res.code != http.StatusCreated {
						t.Fatalf("bind after rekey: status %d (%s), want 201", res.code, res.body)
					}
					if strings.Contains(contents, oldKey) {
						t.Fatal("agent config contains the stale pre-lock API key")
					}
					if !strings.Contains(contents, newKey) {
						t.Fatal("agent config does not contain the replacement API key")
					}
				} else {
					if res.code != http.StatusNotFound || !strings.Contains(res.body, `"code":"RESOURCE_NOT_FOUND"`) {
						t.Fatalf("bind after delete: status %d (%s), want 404 RESOURCE_NOT_FOUND", res.code, res.body)
					}
					if strings.Contains(contents, oldKey) || strings.Contains(contents, "acme") || strings.Contains(contents, "a.example") {
						t.Fatal("deleted provider left an orphan entry or key in agent config")
					}
				}
			})
		}
	}
}

func TestBindErrorAnswers(t *testing.T) {
	ring := &fakeRing{entries: map[string]string{}}
	s, _ := testServer(t, ring)
	created := expect(t, s, "POST", "/inference/providers", newProvider, http.StatusCreated)
	id := idIn(created)

	// UNIQUE conflict on latin_name stays 409 RESOURCE_EXISTS.
	expect(t, s, "POST", "/inference/providers", newProvider, http.StatusConflict,
		`"code":"RESOURCE_EXISTS"`, `"error":"provider already exists: acme"`)

	paths := []string{
		"/inference/agents/opencode/providers",
		"/inference/agents/codex/providers",
		"/inference/agents/claude/providers",
	}

	// Unknown provider stays 404 RESOURCE_NOT_FOUND with the exact message.
	for _, p := range paths {
		expect(t, s, "POST", p, `{"inference_provider_id":"nope"}`, http.StatusNotFound,
			`"code":"RESOURCE_NOT_FOUND"`, `"error":"provider not found: nope"`)
	}

	// Missing API key stays 422 MISSING_CREDENTIAL with the exact message.
	delete(ring.entries, "provider:"+id+":api_key")
	agent := `{"inference_provider_id":"` + id + `"}`
	for _, p := range paths {
		expect(t, s, "POST", p, agent, http.StatusUnprocessableEntity,
			`"code":"MISSING_CREDENTIAL"`, `"error":"inference provider 'Acme' has no stored API key"`)
	}

	// Busy mutation lock maps to 409 SKILL_MUTATION_LOCK_BUSY.
	r := &request{server: s}
	busy := lock.Coded(&lock.Error{Kind: lock.KindWouldBlock, Msg: "mutation lock busy"})
	status, body := errorReply(r.bindFailure(inference.Provider{}, busy))
	if status != http.StatusConflict || body.Code != "SKILL_MUTATION_LOCK_BUSY" || body.Error != "mutation lock busy" {
		t.Fatalf("busy lock reply = %d %+v", status, body)
	}
}
