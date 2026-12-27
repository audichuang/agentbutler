package selfupdate

import "testing"

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.1.10", "0.1.9", true}, {"0.1.9", "0.1.10", false}, {"1.0.0", "1.0.0", false},
		{"1.0.0", "1.0.0-rc.1", true}, {"1.0.0-rc.1", "1.0.0", false}, {"0.2.0", "2.45.0", false},
		{"1.0.0", "dev", false}, {"latest", "1.0.0", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("%s after %s: %t", c.a, c.b, got)
		}
	}
}

func TestPortableDesktopCLI(t *testing.T) {
	defer func() { bundled = "" }()
	bundled = "yes"
	if got := Manager("agentbutler"); got != Desktop {
		t.Fatalf("portable copy managed by %q", got)
	}
}
