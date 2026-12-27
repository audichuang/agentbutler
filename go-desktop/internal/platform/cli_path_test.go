package platform

import "testing"

func TestWithDir(t *testing.T) {
	const dir = `C:\Users\me\AppData\Local\AgentButler\bin`
	for _, c := range []struct {
		list string
		on   bool
		want string
	}{
		{"", true, dir},
		{`%USERPROFILE%\go\bin;C:\x;`, true, dir + `;%USERPROFILE%\go\bin;C:\x;`},
		{`C:\x;"c:\users\me\appdata\local\agentbutler\bin\"`, true, dir + `;C:\x`},
		{dir + `;C:\x;`, true, dir + `;C:\x;`},
		{`C:\x;` + dir + `;C:\y`, false, `C:\x;C:\y`},
		{dir, false, ""},
		{`C:\x;;`, false, `C:\x;;`},
	} {
		if got := withDir(c.list, dir, c.on); got != c.want {
			t.Errorf("%q, on=%t: %q, want %q", c.list, c.on, got, c.want)
		}
	}
}
