package platform

import (
	"log/slog"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/i18n"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/deeplink"
)

// Links answers the deep links as src/App.tsx does. The one that starts the app
// arrives before the window has a view, so its answer waits for Ready.
type Links struct {
	c      *ui.Context
	t      i18n.Table
	failed []string
	shown  []string // the toasts of links that failed, which stay until closed
}

// Receive is the link function of Prepare.
func (l *Links) Receive(intent *logic.DeepLinkIntent, errKey string) {
	if intent == nil {
		slog.Warn("deep link: " + errKey)
		l.failed = append(l.failed, errKey)
		l.show()
		return
	}
	// Not the URL: an MCP link can carry secrets.
	slog.Info("deep link: " + intent.Kind)
	for _, id := range l.shown {
		l.c.CloseToast(id)
	}
	l.shown = nil
	deeplink.Deliver(*intent)
}

// Ready gives the window's context and strings; call it in the view.
func (l *Links) Ready(c *ui.Context, t i18n.Table) {
	l.c, l.t = c, t
	c.Post(l.show)
}

func (l *Links) show() {
	if l.c == nil {
		return
	}
	for _, key := range l.failed {
		l.shown = append(l.shown, kit.Toast(l.c, kit.StatusDanger, l.t.T(key)))
	}
	l.failed = nil
}
