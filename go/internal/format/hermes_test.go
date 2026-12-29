package format

import (
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/model"
)

// A file with nothing but comments is an empty config; a written value is not.
func TestHermesConfigOfComments(t *testing.T) {
	servers := []model.McpServer{{Name: "x", Enabled: true, Transport: model.McpTransport{Type: model.Stdio, Command: "echo"}}}
	for _, original := range []string{"# mine", "# mine\n\n  # more\n"} {
		text, err := serializeHermes(servers, original)
		if err != nil || !strings.HasPrefix(text, strings.TrimSpace(original)+"\n") || !strings.Contains(text, "\nmcp_servers:\n") {
			t.Errorf("%q: %q, %v", original, text, err)
		}
	}
	if text, err := serializeHermes(servers, "- a list\n"); err == nil {
		t.Errorf("a list was replaced: %q", text)
	}
}
