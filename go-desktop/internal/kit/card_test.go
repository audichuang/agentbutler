package kit

import (
	"image/color"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pixels are those of the element named name.
func pixels(t *testing.T, tt *ui.Tester, name string) []color.RGBA {
	t.Helper()
	info, ok := tt.AccessNamed(name)
	if !ok {
		t.Fatalf("no %q", name)
	}
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 800
	b := info.Bounds
	var out []color.RGBA
	for y := int(b.Y * scale); y < int((b.Y+b.H)*scale); y++ {
		for x := int(b.X * scale); x < int((b.X+b.W)*scale); x++ {
			out = append(out, img.RGBAAt(x, y))
		}
	}
	return out
}

// on puts view on a white card.
func on(view func()) func() {
	return func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(Space4), s.Gap(Space4), s.Align(s.Start), s.Background(s.RGB(255, 255, 255))).Children(view)
	}
}

// readable is whether an element shows anything over its fill, the most common
// color of it, that stands out: its text.
func readable(t *testing.T, tt *ui.Tester, name string) (fill color.RGBA, ok bool) {
	t.Helper()
	all := pixels(t, tt, name)
	count := map[color.RGBA]int{}
	for _, c := range all {
		count[c]++
		if count[c] > count[fill] {
			fill = c
		}
	}
	return fill, slices.ContainsFunc(all, func(c color.RGBA) bool { return max(int(c.G)-int(fill.G), int(fill.G)-int(c.G)) > 120 })
}

// Every tag group tells a chosen tag by its fill, on which its text must show.
func TestChosenTagIsFilledAndReadable(t *testing.T) {
	options := []Option{{ID: "a", Label: "Alpha"}, {ID: "b", Label: "Beta"}}
	for name, group := range map[string]func(*ui.Signal[[]string]){
		"card":    func(v *ui.Signal[[]string]) { CardTagGroup("Agents", options, v, true) },
		"filled":  func(v *ui.Signal[[]string]) { FilledTagGroup("Agents", options, v, false) },
		"invalid": func(v *ui.Signal[[]string]) { InvalidTagGroup("Agents", options, v, func() bool { return false }) },
		"plain":   func(v *ui.Signal[[]string]) { TagGroup("Agents", options, v, true, true) },
	} {
		t.Run(name, func(t *testing.T) {
			chosen := ui.NewSignalFunc[[]string](nil, slices.Equal[[]string])
			tt := newTester(t, on(func() { group(chosen) }))
			before, ok := readable(t, tt, "Alpha")
			if !ok {
				t.Error("the text of a tag does not show")
			}
			if err := tt.Click("Alpha"); err != nil {
				t.Fatal(err)
			}
			tt.MoveTo(ui.Point{X: 700, Y: 500})
			tt.Advance(time.Second)
			if !slices.Equal(chosen.Peek(), []string{"a"}) {
				t.Fatalf("chosen %q", chosen.Peek())
			}
			after, ok := readable(t, tt, "Alpha")
			if !ok {
				t.Error("the text of a chosen tag does not show")
			}
			if after == before {
				t.Errorf("a chosen tag keeps the fill %v", before)
			}
			if other, _ := readable(t, tt, "Beta"); other != before {
				t.Errorf("the other tag turned %v", other)
			}
		})
	}
}

// Selecting a marked tag keeps the exact width reserved for its check mark so
// siblings never rewrap, and a long label truncates inside its container.
func TestCardTagGroupKeepsWidthAndClipsLongLabel(t *testing.T) {
	long := "An extraordinarily long agent display name that must truncate inside a 260 DIP container without overflowing"
	options := []Option{{ID: "a", Label: "Alpha"}, {ID: "b", Label: "Beta"}, {ID: "c", Label: long}}
	chosen := ui.NewSignalFunc[[]string](nil, slices.Equal[[]string])
	tt := newTester(t, func() {
		ui.Column().Style(s.Width(260), s.Padding(Space2), s.Align(s.Stretch)).Children(func() {
			CardTagGroup("Agents", options, chosen, true)
		})
	})
	alphaBefore, ok1 := tt.AccessNamed("Alpha")
	betaBefore, ok2 := tt.AccessNamed("Beta")
	longInfo, ok3 := tt.AccessNamed(long)
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("missing tags: %v %v %v", ok1, ok2, ok3)
	}
	if err := tt.Click("Alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(100 * time.Millisecond)
	alphaAfter, _ := tt.AccessNamed("Alpha")
	betaAfter, _ := tt.AccessNamed("Beta")
	if alphaAfter.Bounds.W != alphaBefore.Bounds.W || betaAfter.Bounds != betaBefore.Bounds {
		t.Errorf("toggling shifted layout: alpha %v -> %v, beta %v -> %v", alphaBefore.Bounds, alphaAfter.Bounds, betaBefore.Bounds, betaAfter.Bounds)
	}
	if right := longInfo.Bounds.X + longInfo.Bounds.W; right > 260 {
		t.Errorf("long tag overflowed container: right=%v > 260", right)
	}
}
