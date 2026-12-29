package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const factoryServer = `{"mcpServers":{"foo":{"type":"stdio","command":"npx","args":["-y","x"],"disabledTools":["t"],"disabled":true}}}`

func factoryFoo(t *testing.T, path string) (disabled bool) {
	t.Helper()
	text := strings.Join(strings.Fields(read(path)), "")
	if !strings.Contains(text, `"disabledTools":["t"]`) {
		t.Errorf("%s lost a field: %s", path, text)
	}
	return strings.Contains(text, `"disabled":true`)
}

func TestFactoryTogglesMCP(t *testing.T) {
	for _, scope := range []string{"-g", "-p"} {
		home, root := transferEnv(t)
		if scope == "-g" {
			root = home
		}
		file := filepath.Join(root, ".factory", "mcp.json")
		put(t, file, factoryServer)
		does(t, scope, "-a", "factory", "enable", "mcps", "foo")
		if factoryFoo(t, file) {
			t.Errorf("%s: still disabled: %s", scope, read(file))
		}
		does(t, scope, "-a", "factory", "disable", "mcps", "foo")
		if !factoryFoo(t, file) {
			t.Errorf("%s: still enabled: %s", scope, read(file))
		}
	}
}

// Droid switches a project's server by a copy in the global file, which it then
// uses: the project's file would change for nothing.
func TestFactoryProjectToggleNamesTheGlobalCopy(t *testing.T) {
	home, root := transferEnv(t)
	project, global := filepath.Join(root, ".factory", "mcp.json"), filepath.Join(home, ".factory", "mcp.json")
	put(t, project, factoryServer)
	put(t, global, factoryServer)
	code, stdout, stderr := runCLI("-p", "-a", "factory", "enable", "mcps", "foo")
	if code == 0 || read(project) != factoryServer || read(global) != factoryServer {
		t.Fatalf("exit %d, project %s, global %s", code, read(project), read(global))
	}
	command := commandLine.FindStringSubmatch(stdout + stderr)
	if command == nil {
		t.Fatalf("no command: %s%s", stdout, stderr)
	}
	does(t, strings.Fields(command[1])[1:]...)
	if factoryFoo(t, global) || read(project) != factoryServer {
		t.Errorf("global %s, project %s", read(global), read(project))
	}

	// What cannot be read may hold the copy.
	if err := os.WriteFile(global, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCLI("-p", "-a", "factory", "enable", "mcps", "foo"); code == 0 || read(project) != factoryServer {
		t.Errorf("exit %d with a broken global file, project %s", code, read(project))
	}
}
