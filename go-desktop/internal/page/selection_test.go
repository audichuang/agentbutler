package page_test

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// The multi-select mode without a screen: "a" is what the page shows.
func TestSelectionMode(t *testing.T) {
	ordered := []string{"a", "b", "c", "d"}
	l := page.NewSelection()
	click := func(key string, mods ui.Modifiers, wantSingle, wantOn bool, want ...string) {
		t.Helper()
		_, single := l.Click(key, "a", ordered, mods, false)
		if single != wantSingle || l.On() != wantOn || !slices.Equal(l.Keys(), want) {
			t.Errorf("%s: single %v, on %v, checked %q; want %v, %v, %q", key, single, l.On(), l.Keys(), wantSingle, wantOn, want)
		}
	}
	click("b", 0, true, false)
	click("a", ui.Super, true, false)
	// The one on show counts as the first, a second turns the mode on.
	click("c", ui.Super, true, true, "a", "c")
	click("d", 0, false, true, "a", "c", "d")
	click("a", 0, false, true, "c", "d")
	click("c", 0, false, true, "d")
	click("d", 0, false, false)

	l.Toggle()
	if !l.On() || len(l.Keys()) != 0 {
		t.Errorf("the mode opens %v with %q", l.On(), l.Keys())
	}
	click("b", 0, false, true, "b")
	l.Toggle()
	if l.On() || len(l.Keys()) != 0 {
		t.Errorf("the mode closes %v with %q", l.On(), l.Keys())
	}
	click("b", 0, true, false)
	click("d", ui.Shift, true, true, "b", "c", "d")
}

// Two lists of one page are in the mode together, and leave it together.
func TestSelectionsBeside(t *testing.T) {
	one := page.NewSelection()
	two := one.Beside()
	expect := func(when string, on bool, first, second []string) {
		t.Helper()
		if one.On() != on || two.On() != on || !slices.Equal(one.Keys(), first) || !slices.Equal(two.Keys(), second) {
			t.Errorf("%s: on %v %v, checked %q %q; want %v, %q %q", when, one.On(), two.On(), one.Keys(), two.Keys(), on, first, second)
		}
	}
	one.Click("b", "a", []string{"a", "b"}, ui.Super, false)
	expect("several without the mode", false, []string{"a", "b"}, nil)
	two.Click("x", "", []string{"x", "y"}, ui.Super, true)
	expect("a click in the other list", false, nil, nil)
	one.Click("b", "a", []string{"a", "b"}, ui.Super, false)
	two.Toggle()
	expect("several taken along", true, []string{"a", "b"}, nil)
	two.Click("x", "", []string{"x", "y"}, 0, true)
	one.Click("a", "", []string{"a", "b"}, 0, false)
	one.Click("b", "", []string{"a", "b"}, 0, false)
	expect("one list empty", true, nil, []string{"x"})
	two.Click("x", "", []string{"x", "y"}, 0, true)
	expect("both empty", false, nil, nil)
}
