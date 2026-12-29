package kit

import (
	"image/color"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The colors just below and beside a box at 20,20 in a light window, where a
// shadow would show.
func below(t *testing.T, body func()) (page, edge color.RGBA) {
	t.Helper()
	tt := ui.NewTester(func() {
		ui.Column().Style(
			s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Align(s.Stretch), s.Background(SurfaceSecondary),
		).Children(body)
	}, 300, 200)
	defer tt.Close()
	tt.SetDark(false)
	img := tt.Image()
	page = img.RGBAAt(5, 190)
	for y := 190; y > 20; y-- {
		if c := img.RGBAAt(150, y); c == (color.RGBA{255, 255, 255, 255}) {
			return page, img.RGBAAt(150, y+1)
		}
	}
	t.Fatal("no surface drawn")
	return
}

// A white surface on the white page is told by its hairline alone.
func TestSurfacesHaveAnEdge(t *testing.T) {
	page, card := below(t, func() { Card().Style(s.Height(60)) })
	if card == page {
		t.Errorf("a card has no edge: %v", card)
	}
	if _, got := below(t, func() { Accordion("title", "", ui.NewSignal(false), nil) }); got != card {
		t.Errorf("below an accordion: %v, want a card's edge %v", got, card)
	}
}

func TestFocusRingIsOverTheShadow(t *testing.T) {
	ring := func(shadow []s.BoxShadow) color.RGBA {
		_, edge := below(t, func() {
			ui.Box().Style(s.Height(60), s.Background(Surface), s.Shadow(shadow))
		})
		return edge
	}
	want := ring([]s.BoxShadow{{Spread: 2, Color: Focus}})
	if got := ring(FocusShadow); got != want {
		t.Errorf("focus ring is %v, want %v", got, want)
	}
}
