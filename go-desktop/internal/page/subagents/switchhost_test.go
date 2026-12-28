package subagents_test

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

// otherHost is a second server, and what it is sent.
func otherHost(t *testing.T) (*api.Client, *stub.SubagentsNet) {
	t.Helper()
	server := httptest.NewServer(stub.New(stub.Options{Page: "sub-agents"}))
	t.Cleanup(server.Close)
	client := api.New(server.URL + "/api/v1")
	net := stub.NewSubagentsNet(nil)
	client.HTTP = &http.Client{Transport: net}
	return client, net
}

func (s screen) pass(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		s.Advance(50 * time.Millisecond)
	}
}

// A write goes to the host that was shown when its button was pressed, however
// late its goroutine gets to run.
func TestAWriteStaysOnTheHostItWasPressedOn(t *testing.T) {
	for name, c := range map[string]struct {
		ready  func(s screen)
		button string
		writes int
	}{
		"create": {screen.form, "createSubAgent", 1},
		"delete": {func(s screen) {
			s.click("code-reviewer")
			s.click(t9n.T("deleteSubAgent"))
		}, "deleteSubAgent", 2},
		"transfer": {func(s screen) {
			s.choose()
			s.pick("Codex")
		}, "transfer", 1},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, stub.Options{}, projects)
			c.ready(s)
			client, other := otherHost(t)
			s.wait("the button", func() bool { b, ok := s.button(t9n.T(c.button)); return ok && !b.Disabled })
			b, _ := s.button(t9n.T(c.button))
			// With one processor the press's goroutine waits for this one to
			// block, so the switch comes first.
			defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
			s.ClickAt(b.Bounds.Center())
			s.Env.Switch("other")
			s.Env.Serve(client)
			s.wait("the writes", func() bool { return len(s.net.Writes())+len(other.Writes()) >= c.writes })
			s.pass(300 * time.Millisecond)
			if got := other.Writes(); len(got) != 0 {
				t.Errorf("the other host was sent %q", got)
			}
			if got := s.net.Writes(); len(got) != c.writes {
				t.Errorf("the first host was sent %q", got)
			}
		})
	}
}

// Saving reads first and writes after: a switch between the two must not move
// the write.
func TestAnEditStaysOnTheHostItWasCheckedOn(t *testing.T) {
	s := open(t, stub.Options{}, nil, hold("GET", "agents/claude/sub-agents/test-writer"))
	s.click("test-writer")
	s.click(t9n.T("editSubAgent"))
	s.fill(t9n.T("subAgentDescription"), "Mine.")
	s.press(t9n.T("save"))
	s.wait("the check", func() bool { return s.net.Held() > 0 })
	client, other := otherHost(t)
	s.Env.Switch("other")
	s.Env.Serve(client)
	s.net.Release()
	s.wait("the write", func() bool { return len(s.net.Writes())+len(other.Writes()) > 0 })
	s.pass(300 * time.Millisecond)
	if got := other.Writes(); len(got) != 0 {
		t.Errorf("the other host was sent %q", got)
	}
	if got := s.net.Writes(); len(got) != 1 {
		t.Errorf("the first host was sent %q", got)
	}
}
