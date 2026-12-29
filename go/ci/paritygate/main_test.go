package main

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestGate(t *testing.T) {
	ev := func(action, test string) string {
		return `{"Action":"` + action + `","Package":"example.com/m/internal/parity","Test":"` + test + `"}` + "\n"
	}
	cases := []struct {
		name, events, allow string
		ok                  bool
	}{
		{"executed", ev("pass", "TestA/x") + ev("pass", "TestA"), "", true},
		{"nothing ran", "", "", false},
		{"other package only", `{"Action":"pass","Package":"example.com/m/other","Test":"TestA"}`, "", false},
		{"only a parent of skips", ev("skip", "TestA/x") + ev("pass", "TestA"), "linux internal/parity TestA/x # why", false},
		{"skip", ev("pass", "TestA") + ev("skip", "TestB"), "", false},
		{"allowed skip", ev("pass", "TestA") + ev("skip", "TestB"), "# c\nlinux internal/parity TestB # why\n", true},
		{"allowed but ran", ev("pass", "TestA") + ev("pass", "TestB"), "linux internal/parity TestB # why", false},
		{"allowed parent that ran", ev("skip", "TestB/x") + ev("pass", "TestB"), "linux internal/parity TestB # why\nlinux internal/parity TestB/x # why", false},
		{"ran here, allowed elsewhere", ev("pass", "TestA"), "windows internal/parity TestA # why", true},
		{"allowed on another OS", ev("pass", "TestA") + ev("skip", "TestB"), "windows internal/parity TestB # why", false},
		{"allowed in another package", ev("pass", "TestA") + ev("skip", "TestB"), "linux internal/git TestB # why", false},
		{"skip in another package", ev("pass", "TestA") + `{"Action":"skip","Package":"example.com/m/internal/git","Test":"TestB"}`, "", false},
		{"package without tests", ev("pass", "TestA") + `{"Action":"skip","Package":"example.com/m/internal/git"}`, "", true},
	}
	for _, c := range cases {
		allowed, err := parseAllow(c.allow, "linux")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := gate(strings.NewReader(c.events), io.Discard, allowed, true); (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %t", c.name, err, c.ok)
		}
	}
	if _, err := parseAllow("linux internal/parity TestB", "linux"); err == nil {
		t.Error("an entry without a reason was accepted")
	}
}

// CI is the only place that runs the gate, so a merge that leaves the list
// unreadable has to fail here first.
func TestAllowListParses(t *testing.T) {
	text, err := os.ReadFile("../parity-skips.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseAllow(string(text), "windows"); err != nil {
		t.Fatal(err)
	}
}

// Several tests run at once: the output of each stays together, and one that never
// ended is named and shown.
func TestGateKeepsTheOutputOfATestTogether(t *testing.T) {
	out := func(test, text string) string {
		return `{"Action":"output","Package":"m/internal/parity","Test":"` + test + `","Output":"` + text + `\n"}` + "\n"
	}
	events := out("TestA", "=== RUN TestA") + out("TestB", "=== RUN TestB") + out("TestA/x", "a1") + out("TestB", "b1") + out("TestA", "a2") +
		`{"Action":"pass","Package":"m/internal/parity","Test":"TestA"}` + "\n" + out("TestB", "b2")
	var log strings.Builder
	if _, err := gate(strings.NewReader(events), &log, nil, true); err != nil {
		t.Fatal(err)
	}
	if want := "=== RUN TestA\n=== RUN TestB\na1\na2\nb1\nb2\n"; log.String() != want {
		t.Errorf("%q, want %q", log.String(), want)
	}
}

func parts(t *testing.T, names []string, of int, weights map[string]float64) (all []string, loads []float64) {
	t.Helper()
	for i := range of {
		mine, err := share(names, fmt.Sprintf("%d/%d", i+1, of), weights)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, mine...)
		load := 0.0
		for _, name := range mine {
			load += cmp.Or(weights[name], 1)
		}
		loads = append(loads, load)
	}
	return all, loads
}

// Together the parts are the whole list, each test once, whatever the weights say.
func TestShare(t *testing.T) {
	names := testNames("TestB\nTestA\nFuzzD\nTestC\nBenchmarkE\nok  \texample.com/m/internal/parity\t0.1s\n")
	for _, weights := range []map[string]float64{nil, {"TestB": 90, "TestGone": 500}, {"TestA": 9, "TestB": 9, "TestC": 9, "FuzzD": 9}} {
		all, _ := parts(t, names, 3, weights)
		slices.Sort(all)
		if want := []string{"FuzzD", "TestA", "TestB", "TestC"}; !slices.Equal(all, want) {
			t.Errorf("%v: the parts hold %v, want %v", weights, all, want)
		}
	}
	if _, loads := parts(t, names, 2, map[string]float64{"TestB": 3}); !slices.Equal(loads, []float64{3, 3}) {
		t.Errorf("uneven parts: %v", loads)
	}
	for _, part := range []string{"0/3", "4/3", "x", "5/5"} {
		if _, err := share(names, part, nil); err == nil {
			t.Errorf("part %s was accepted", part)
		}
	}
}

func TestUnskipped(t *testing.T) {
	for skip, want := range map[string][]string{"^TestB": {"TestA"}, "^TestB|/x$": {"TestA"}, "/x$|^TestB": {"TestA", "TestBlocked"}, "^TestB/x$": {"TestA", "TestBlocked"}} {
		if got, err := unskipped([]string{"TestA", "TestBlocked"}, []string{"-skip", skip}); err != nil || !slices.Equal(got, want) {
			t.Errorf("-skip %s leaves %v, %v, want %v", skip, got, err, want)
		}
	}
}

// A slow package counts as its two halves.
func TestPartsOfTheRestAreTheRest(t *testing.T) {
	t.Chdir("../..")
	rest, err := packages("rest", nil)
	if err != nil {
		t.Fatal(err)
	}
	git := slices.IndexFunc(rest, func(pkg string) bool { return strings.HasSuffix(pkg, "/internal/git") })
	rest = append(rest, rest[git]+" 2/2")
	rest[git] += " 1/2"
	var all []string
	for _, part := range []string{"rest 1/3", "rest 2/3", "rest 3/3"} {
		pkgs, err := packages(part, map[string]float64{"internal/git": 180})
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, pkgs...)
	}
	slices.Sort(rest)
	slices.Sort(all)
	if !slices.Equal(all, rest) {
		t.Errorf("the parts hold %v, want %v", all, rest)
	}
}

// A weight for a test that was renamed would leave the new name without one.
func TestWeightsNameWhatExists(t *testing.T) {
	text, err := os.ReadFile("../parity-weights.txt")
	if err != nil {
		t.Fatal(err)
	}
	weights, err := parseWeights(string(text), "windows")
	if err != nil {
		t.Fatal(err)
	}
	var source strings.Builder
	files, _ := filepath.Glob("../../internal/*/*_test.go")
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		source.Write(content)
	}
	for name := range weights {
		if strings.HasPrefix(name, "Test") {
			if !strings.Contains(source.String(), "func "+name+"(") {
				t.Errorf("no test %s", name)
			}
		} else if files, _ := filepath.Glob("../../" + name + "/*_test.go"); len(files) == 0 {
			t.Errorf("no package %s with tests", name)
		}
	}
	for _, bad := range []string{"TestA 1", "TestA 1 x", "TestA 1 0"} {
		if _, err := parseWeights(bad, "linux"); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
