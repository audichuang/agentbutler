package kit

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Under Reduce Motion, Links shows the finished picture on the very first frame
// and schedules no animation frame.
func TestLinksReduceMotion(t *testing.T) {
	marks := []*ui.SVG{SVG("BookOpen"), SVG("Server"), SVG("CpuChip"), SVG("PuzzlePiece")}
	render := func(reduce bool, advance time.Duration) ([]byte, bool) {
		var began time.Time
		tt := ui.NewTesterWith(func() {
			Themes(ui.Current())
			Links(HueSkill, "BookOpen", marks, &began)
		}, 400, 200, ui.TesterOptions{ReduceMotion: reduce})
		defer tt.Close()
		if advance > 0 {
			tt.Advance(advance)
		}
		return bytes.Clone(tt.Image().Pix), tt.FrameRequested()
	}

	finished, _ := render(false, 2*time.Second)
	normalFirst, _ := render(false, 0)
	if bytes.Equal(normalFirst, finished) {
		t.Fatal("normal motion already finished on frame 0")
	}

	reducedFirst, req := render(true, 0)
	if !bytes.Equal(reducedFirst, finished) {
		t.Error("Reduce Motion did not show the finished picture on the first frame")
	}
	if req {
		t.Error("Reduce Motion requested an animation frame")
	}
}

// LinksSides draws tinted left tiles and neutral right tiles with the same
// motion, and shows the finished picture at once under Reduce Motion.
func TestLinksSidesMotionAndReduceMotion(t *testing.T) {
	folderHue := Hue{Ink: AccentSoftForeground, Soft: AccentSoft}
	left := []LinkNode{
		{SVG: SVG("BookOpen"), Hue: HueSkill},
		{SVG: SVG("Server"), Hue: HueMCP},
		{SVG: SVG("CpuChip"), Hue: HueSubAgent},
	}
	right := []LinkNode{
		{SVG: SVG("CommandLine")},
		{SVG: SVG("GlobeAlt")},
	}
	render := func(reduce bool, advance time.Duration) ([]byte, bool) {
		var began time.Time
		tt := ui.NewTesterWith(func() {
			Themes(ui.Current())
			LinksSides(folderHue, "Folder", left, right, &began)
		}, 400, 240, ui.TesterOptions{ReduceMotion: reduce})
		defer tt.Close()
		if advance > 0 {
			tt.Advance(advance)
		}
		return bytes.Clone(tt.Image().Pix), tt.FrameRequested()
	}

	first, _ := render(false, 0)
	finished, _ := render(false, 2*time.Second)
	if bytes.Equal(first, finished) {
		t.Fatal("LinksSides did not animate under normal motion")
	}
	reducedFirst, req := render(true, 0)
	if !bytes.Equal(reducedFirst, finished) {
		t.Error("LinksSides with Reduce Motion did not show the finished picture on the first frame")
	}
	if req {
		t.Error("LinksSides with Reduce Motion requested an animation frame")
	}
}
