package api

import (
	"encoding/json"
	"github.com/audichuang/agentbutler/go/internal/model"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCurrentGoogleAgent(t *testing.T) {
	s, _ := testServer(t, nil)
	code, body := call(s, "GET", "/agents", "")
	var roster []agentInfo
	if code != 200 || json.Unmarshal([]byte(body), &roster) != nil {
		t.Fatal(code, body)
	}
	var ids []model.AgentType
	for _, d := range roster {
		if d.ID == "gemini" {
			t.Fatal("Gemini CLI still listed")
		}
		ids = append(ids, d.ID)
	}
	if !slices.Equal(ids, model.AllAgents) || !slices.Contains(ids, model.Antigravity) {
		t.Fatal(ids)
	}
	t.Setenv("PATH", t.TempDir())
	available := func() bool {
		code, body := call(s, "GET", "/agents/availability", "")
		var rows []struct {
			ID        string
			Available bool `json:"is_available"`
		}
		if code != 200 || json.Unmarshal([]byte(body), &rows) != nil {
			t.Fatal(code, body)
		}
		for _, row := range rows {
			if row.ID == "antigravity" {
				return row.Available
			}
		}
		t.Fatal("missing Antigravity")
		return false
	}
	dir := filepath.Join(os.Getenv("HOME"), ".gemini")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if available() {
		t.Fatal("legacy directory alone counted as installed")
	}
	if err := os.Mkdir(filepath.Join(dir, "config"), 0755); err != nil {
		t.Fatal(err)
	}
	if !available() {
		t.Fatal("configuration was not detected")
	}
}
