package page_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// The lines are drawn once: made anew later, the picture is finished at once.
func TestLinksAreDrawnOnce(t *testing.T) {
	var began time.Time
	again := ui.NewSignal(0)
	tt := ui.NewTester(func() {
		kit.Themes(ui.Current())
		kit.DynamicOn(again.Get, func(int) { page.Links(page.Marks["skills"], page.KnownAgents, &began) })
	}, 400, 200)
	t.Cleanup(tt.Close)
	shot := func() []byte { return bytes.Clone(tt.Image().Pix) }
	first := shot()
	tt.Advance(300 * time.Millisecond)
	if bytes.Equal(first, shot()) {
		t.Error("nothing is drawn in the first moments")
	}
	tt.Advance(2 * time.Second)
	done := shot()
	if bytes.Equal(first, done) {
		t.Error("the lines are never drawn")
	}
	again.Set(1)
	tt.Advance(time.Millisecond)
	if !bytes.Equal(done, shot()) {
		t.Error("made anew, it starts over")
	}
}
