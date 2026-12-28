package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// The Go form of Rust's exhaustive scope_policy match: a new command fails here
// until it is classified.
func TestEveryCommandHasAScopePolicy(t *testing.T) {
	seen := map[string]bool{}
	var walk func(*cobra.Command)
	walk = func(cmd *cobra.Command) {
		leaf := true
		for _, sub := range cmd.Commands() {
			if sub.Name() != "help" {
				leaf = false
				walk(sub)
			}
		}
		if !leaf {
			return
		}
		path := commandPath(cmd)
		seen[path] = true
		if _, ok := scopePolicies[path]; !ok {
			t.Errorf("%q is not in scopePolicies", path)
		}
	}
	walk((&app{}).newRoot())
	for path := range scopePolicies {
		if !seen[path] {
			t.Errorf("scopePolicies names %q, which is not a command", path)
		}
	}
}

// The examples of clap's own suggestion tests.
func TestSimilar(t *testing.T) {
	for _, c := range []struct {
		word             string
		candidates, want []string
	}{
		{"te", []string{"test", "temp", "possible"}, []string{"test", "temp"}},
		{"hahaahahah", []string{"test", "possible"}, nil},
		{"alignmentScorr", []string{"test", "alignmentScore", "alignmentStart"}, []string{"alignmentStart", "alignmentScore"}},
		{"", []string{"test"}, nil},
	} {
		if got := similar(c.word, c.candidates); !slices.Equal(got, c.want) {
			t.Errorf("similar(%q) = %q, want %q", c.word, got, c.want)
		}
	}
}

// A stored provider stays with the aghub that made it: here the word is no
// command, and no help names it.
func TestInferenceIsNoCommand(t *testing.T) {
	code, _, stderr := runCLI("inference", "list")
	if code != 2 || !strings.Contains(stderr, "unrecognized subcommand 'inference'") {
		t.Errorf("exit %d: %s", code, stderr)
	}
	if _, help, _ := runCLI("--help"); !strings.Contains(help, "plugin") || strings.Contains(help, "inference") {
		t.Errorf("--help: %s", help)
	}
}
