package pagetest

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// ChecksLastRow scrolls the list with the row name to its end, in a window too
// low for it, and checks the row by its box, if it has one, while the bar of
// the selection shows. The list column is the one at x.
func ChecksLastRow(t *testing.T, tt *ui.Tester, x float32, name string, box bool) {
	t.Helper()
	tt.Resize(1200, 400)
	tt.Advance(time.Second)
	tt.Wheel(ui.Point{X: x, Y: 250}, 0, 10000, true, 0)
	tt.Advance(time.Second)
	row, ok := tt.AccessNamed(name)
	if !ok || row.Checked {
		t.Fatalf("row %q shown %v, checked %v", name, ok, row.Checked)
	}
	bar := ui.Rect{}
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleToolbar {
			bar = a.Bounds
		}
	}
	if bar.H == 0 || row.Bounds.Y+row.Bounds.H > bar.Y {
		t.Errorf("the last row %v is not over the bar %v", row.Bounds, bar)
	}
	if !box {
		return
	}
	tt.ClickAt(ui.Point{X: row.Bounds.X + 24, Y: row.Bounds.Center().Y})
	tt.Advance(time.Second)
	// The row of a virtual list is an option around the one that is checked.
	if !slices.ContainsFunc(tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Name == name && a.Checked }) {
		t.Errorf("the box of %q at %v cannot be pressed", name, row.Bounds)
	}
}
