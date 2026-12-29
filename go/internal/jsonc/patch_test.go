package jsonc

import (
	"strings"
	"testing"
)

// Readers take the last of two equal keys: an edit changes that one and leaves
// what it was not asked to change, a rename or delete lets no older one back in.
func TestDuplicateKeys(t *testing.T) {
	const src = `{
  "mcpServers": {"stale": {"command": "stale"}},
  "mcpServers": {
    "keep": {"command": "stay"}, // keep
    // kept for later
    "github": {"command": "old"},
    // in use
    "github": {"command": "real", "command": "real2"},
    "last": "z"
  }
}
`
	server := func(command string) *Object { return NewObject("command", command) }
	edit := func(servers *Object) string {
		out, err := Edit(src, NewObject("mcpServers", servers), "mcpServers")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	renamed, ok := Rename(src, []string{"mcpServers"}, "github", "gh", false)
	if !ok {
		t.Fatal("not renamed")
	}
	for _, c := range []struct{ name, got, want string }{
		{"nothing", edit(NewObject("keep", server("stay"), "github", server("real2"), "last", "z")), src},
		{"another", edit(NewObject("keep", server("new"), "github", server("real2"), "last", "z")), strings.Replace(src, "stay", "new", 1)},
		{"it", edit(NewObject("keep", server("stay"), "github", server("new"), "last", "z")), strings.Replace(src, "real2", "new", 1)},
		{"rename", renamed, strings.Replace(strings.Replace(src, "    \"github\": {\"command\": \"old\"},\n", "", 1), "github", "gh", 1)},
	} {
		if c.got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.name, c.got, c.want)
		}
	}
	if got := edit(NewObject("keep", server("stay"), "last", "z")); strings.Contains(got, "github") || !strings.Contains(got, "// keep") {
		t.Errorf("delete: %s", got)
	}
}
