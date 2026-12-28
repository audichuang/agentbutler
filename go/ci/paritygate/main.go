// Command paritygate runs `go test -json ./...` from the module root and fails
// when the tests fail, when internal/parity executed no case, when any test of
// any package skipped that ci/parity-skips.txt does not allow on this OS, or
// when the file allows one here that ran: a merge can bring a stale entry back.
// Its arguments go to go test, as in -skip; $AGHUB_CI_SKIPS names further kinds
// of skips ("windows-nosymlink") that apply besides the GOOS. $AGHUB_CI_PART
// splits the run over machines: "1/3" is a third of the tests of internal/parity,
// "rest" every other package, "rest 1/2" half of those, by the seconds in
// ci/parity-weights.txt. $AGHUB_PARITY_BINARY is a compiled internal/parity.
package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const parityPackage = "/internal/parity"

// Above go test's 10 minute default: a part of internal/parity that takes 23
// minutes on one runner took over 30 on another.
const timeout = "50m"

type event struct{ Action, Package, Test, Output string }

// parseAllow reads "os package TestName # reason" lines and returns the
// "package TestName" entries of kinds; an entry without a reason is an error.
func parseAllow(text string, kinds ...string) (map[string]bool, error) {
	allowed := map[string]bool{}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		entry, reason, _ := strings.Cut(line, "#")
		fields := strings.Fields(entry)
		if len(fields) != 3 || strings.TrimSpace(reason) == "" {
			return nil, fmt.Errorf("allow list entry %q is not `os package test # reason`", line)
		}
		if slices.Contains(kinds, fields[0]) {
			allowed[fields[1]+" "+fields[2]] = true
		}
	}
	return allowed, nil
}

// allows matches a "package test" key with any amount of the module path cut off.
func allows(allowed map[string]bool, key string) bool {
	for ok := true; ok; _, key, ok = strings.Cut(key, "/") {
		if allowed[key] {
			return true
		}
	}
	return false
}

// gate echoes the test output to log, a top-level test at a time as several run at
// once, and judges the results.
func gate(events io.Reader, log io.Writer, allowed map[string]bool, parity bool) (string, error) {
	results := map[string]string{}
	pending := map[string]string{}
	defer func() { // of tests that never ended
		for _, key := range slices.Sorted(maps.Keys(pending)) {
			io.WriteString(log, pending[key])
		}
	}()
	dec := json.NewDecoder(events)
	for {
		var e event
		if err := dec.Decode(&e); err == io.EOF {
			break
		} else if err != nil {
			return "", fmt.Errorf("reading go test -json: %w", err)
		}
		done := e.Action == "pass" || e.Action == "fail" || e.Action == "skip"
		top, _, inner := strings.Cut(e.Test, "/")
		key := e.Package + " " + top
		if e.Test == "" || !inner && strings.HasPrefix(e.Output, "=== RUN") { // names a test that hangs
			io.WriteString(log, e.Output)
		} else {
			pending[key] += e.Output
		}
		if done && !inner {
			io.WriteString(log, pending[key])
			delete(pending, key)
		}
		// A package without test files "skips" with no test name.
		if done && e.Test != "" {
			results[e.Package+" "+e.Test] = e.Action
		}
	}

	executed := 0
	var skipped, refused, stale []string
	for name, action := range results {
		if action == "skip" {
			skipped = append(skipped, name)
			if !allows(allowed, name) {
				refused = append(refused, name)
			}
			continue
		}
		if allows(allowed, name) {
			stale = append(stale, name)
		}
		if pkg, _, _ := strings.Cut(name, " "); !strings.HasSuffix(pkg, parityPackage) {
			continue
		}
		// A parent of subtests is not a case of its own.
		leaf := true
		for other := range results {
			if strings.HasPrefix(other, name+"/") {
				leaf = false
				break
			}
		}
		if leaf {
			executed++
		}
	}
	slices.Sort(skipped)
	slices.Sort(refused)
	slices.Sort(stale)

	summary := fmt.Sprintf("### Tests\n\nexecuted parity cases: %d, skipped tests: %d\n", executed, len(skipped))
	for _, name := range skipped {
		summary += fmt.Sprintf("- skipped: `%s` (allowed: %t)\n", name, allows(allowed, name))
	}
	if parity && executed == 0 {
		return summary, errors.New("internal/parity executed no case")
	}
	if len(refused) > 0 {
		return summary, fmt.Errorf("skipped without an allow list entry: %s", strings.Join(refused, ", "))
	}
	if len(stale) > 0 {
		return summary, fmt.Errorf("allowed to skip here but ran, remove the entry: %s", strings.Join(stale, ", "))
	}
	return summary, nil
}

// testNames are the tests in the output of go test -list.
func testNames(list string) []string {
	var names []string
	for _, line := range strings.Fields(list) {
		if strings.HasPrefix(line, "Test") || strings.HasPrefix(line, "Fuzz") || strings.HasPrefix(line, "Example") {
			names = append(names, line)
		}
	}
	return names
}

// unskipped leaves out the tests that a -skip of flags takes whole: they would hold
// a place in a part. One that also names subtests is left to the test program.
func unskipped(names, flags []string) ([]string, error) {
	i := slices.Index(flags, "-skip")
	if i < 0 || i+1 == len(flags) || strings.Contains(flags[i+1], "/") {
		return names, nil
	}
	skip, err := regexp.Compile(flags[i+1])
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(names, skip.MatchString), nil
}

// parseWeights reads "name windows elsewhere" lines, the seconds that a test of
// internal/parity or a package takes.
func parseWeights(text, goos string) (map[string]float64, error) {
	weights := map[string]float64{}
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if len(fields) != 3 {
			return nil, fmt.Errorf("weight %q is not `name windows elsewhere`", line)
		}
		column := fields[2]
		if goos == "windows" {
			column = fields[1]
		}
		seconds, err := strconv.ParseFloat(column, 64)
		if err != nil || seconds <= 0 {
			return nil, fmt.Errorf("weight %q is not a number of seconds", line)
		}
		weights[fields[0]] = seconds
	}
	return weights, nil
}

// share is the part-th of the parts that names fall into, the slowest first and
// each into the part with the least to do. Weights only move names between parts:
// one without a weight counts as a second, a weight without a name for nothing.
func share(names []string, part string, weights map[string]float64) ([]string, error) {
	var i, of int
	if _, err := fmt.Sscanf(part, "%d/%d", &i, &of); err != nil || i < 1 || i > of {
		return nil, fmt.Errorf("AGHUB_CI_PART=%q is not like `1/3`, `rest` or `rest 1/2`", part)
	}
	weight := func(name string) float64 {
		if _, pkg, ok := strings.Cut(name, "/go/"); ok {
			name = pkg
		}
		if seconds, ok := weights[name]; ok {
			return seconds
		}
		return 1
	}
	names = slices.Clone(names)
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(weight(b), weight(a)), cmp.Compare(a, b)) })
	var out []string
	load := make([]float64, of)
	for _, name := range names {
		least := slices.Index(load, slices.Min(load))
		load[least] += weight(name)
		if least == i-1 {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("part %s of %d is empty", part, len(names))
	}
	return out, nil
}

// halved is the seconds from which on a package is shared out in two halves, as it
// would outlast every other part.
const halved = 120

// packages is what go test gets for a part that is not one of internal/parity:
// packages, and "package 1/2" for half the tests of one.
func packages(part string, weights map[string]float64) ([]string, error) {
	if part == "" {
		return []string{"./..."}, nil
	}
	out, err := exec.Command("go", "list", "./...").Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	pkgs := slices.DeleteFunc(strings.Fields(string(out)), func(pkg string) bool { return strings.HasSuffix(pkg, parityPackage) })
	of := strings.TrimSpace(strings.TrimPrefix(part, "rest"))
	if of == "" {
		return pkgs, nil
	}
	weights = maps.Clone(weights)
	var items []string
	for _, pkg := range pkgs {
		_, name, _ := strings.Cut(pkg, "/go/")
		if weights[name] < halved {
			items = append(items, pkg)
			continue
		}
		for _, half := range []string{" 1/2", " 2/2"} {
			weights[name+half] = weights[name] / 2
			items = append(items, pkg+half)
		}
	}
	return share(items, of, weights)
}

// runPackages runs what packages names and writes the events.
func runPackages(what []string, weights map[string]float64, flags []string, events io.Writer) error {
	// -count=1: a cached result would not have run against this oracle.
	args := append([]string{"test", "-count=1", "-timeout=" + timeout, "-json"}, flags...)
	// Windows: several packages take turns on the one real profile.
	if runtime.GOOS == "windows" && os.Getenv("AGHUB_PARITY_REAL_HOME") == "1" {
		args = append(args, "-p=1")
	}
	var whole []string
	var errs []error
	run := func(more ...string) {
		cmd := exec.Command("go", append(slices.Clone(args), more...)...)
		cmd.Stdout, cmd.Stderr = events, os.Stderr
		errs = append(errs, cmd.Run())
	}
	for _, item := range what {
		pkg, half, ok := strings.Cut(item, " ")
		if !ok {
			whole = append(whole, pkg)
			continue
		}
		out, err := exec.Command("go", "test", "-list", ".", pkg).CombinedOutput()
		if err != nil {
			return fmt.Errorf("go test -list: %w\n%s", err, out)
		}
		names, err := share(testNames(string(out)), half, weights)
		if err != nil {
			return err
		}
		run("-run=^("+strings.Join(names, "|")+")$", pkg)
	}
	if len(whole) > 0 {
		run(whole...)
	}
	return errors.Join(errs...)
}

// alone are the tests that nothing else runs beside on macOS: on the three cores of
// its runner the server peaked at 56 MB of the 64 allowed, at 50 to 54 by itself.
// Linux has four and stays at 51.
var alone = []string{"TestAPIMemory", "TestAPISourcesMemory"}

// processes is how many of them run a machine's part of internal/parity: each
// sandbox has a home of its own, and much of the time is spent waiting for locks.
// On Windows the home is the user's: go/ci/windows-profiles.ps1 has one gate per user.
func processes() int {
	if runtime.GOOS == "windows" {
		return 1
	}
	return 4
}

// runParity runs a part of internal/parity and writes its events, line by line.
func runParity(part string, weights map[string]float64, flags []string, events io.Writer) error {
	bin := os.Getenv("AGHUB_PARITY_BINARY")
	if bin == "" {
		dir, err := os.MkdirTemp("", "paritygate")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		bin = filepath.Join(dir, "parity.test")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		if out, err := exec.Command("go", "test", "-c", "-o", bin, "."+parityPackage).CombinedOutput(); err != nil {
			return fmt.Errorf("go test -c: %w\n%s", err, out)
		}
	}
	list := exec.Command(bin, "-test.list=.")
	list.Dir = "." + parityPackage
	out, err := list.CombinedOutput()
	if err != nil {
		return fmt.Errorf("-test.list: %w\n%s", err, out)
	}
	names, err := unskipped(testNames(string(out)), flags)
	if err != nil {
		return err
	}
	if names, err = share(names, part, weights); err != nil {
		return err
	}
	args := []string{"-test.v=test2json", "-test.paniconexit0", "-test.timeout=" + timeout}
	for _, flag := range flags {
		if name, ok := strings.CutPrefix(flag, "-"); ok {
			flag = "-test." + name
		}
		args = append(args, flag)
	}
	var mu sync.Mutex
	run := func(names []string) error {
		// A filter and not the parent of the tests, which would inherit that it
		// ignores SIGINT.
		tests := exec.Command(bin, append(slices.Clone(args), "-test.run=^("+strings.Join(names, "|")+")$")...)
		tests.Dir = list.Dir
		convert := exec.Command("go", "tool", "test2json", "-t", "-p", "github.com/audichuang/agentbutler/go"+parityPackage)
		convert.Stderr = os.Stderr
		said, err := tests.StdoutPipe()
		tests.Stderr, convert.Stdin = tests.Stdout, said
		converted, err2 := convert.StdoutPipe()
		if err = errors.Join(err, err2); err == nil {
			err = errors.Join(tests.Start(), convert.Start())
		}
		if err != nil {
			return err
		}
		for lines := bufio.NewReader(converted); ; {
			line, err := lines.ReadBytes('\n')
			mu.Lock()
			events.Write(line)
			mu.Unlock()
			if err != nil {
				break
			}
		}
		return errors.Join(convert.Wait(), tests.Wait())
	}
	var errs []error
	names = slices.DeleteFunc(names, func(name string) bool {
		if runtime.GOOS == "darwin" && slices.Contains(alone, name) {
			errs = append(errs, run([]string{name}))
			return true
		}
		return false
	})
	var wg sync.WaitGroup
	side := make([]error, min(processes(), len(names)))
	for n := range side {
		mine, err := share(names, fmt.Sprintf("%d/%d", n+1, len(side)), weights)
		if err != nil {
			return err
		}
		wg.Go(func() { side[n] = run(mine) })
	}
	wg.Wait()
	return errors.Join(append(errs, side...)...)
}

func run() error {
	text, err := os.ReadFile("ci/parity-skips.txt")
	if err != nil {
		return err
	}
	allowed, err := parseAllow(string(text), append(strings.Split(os.Getenv("AGHUB_CI_SKIPS"), ","), runtime.GOOS)...)
	if err != nil {
		return err
	}
	text, err = os.ReadFile("ci/parity-weights.txt")
	if err != nil {
		return err
	}
	weights, err := parseWeights(string(text), runtime.GOOS)
	if err != nil {
		return err
	}
	part := os.Getenv("AGHUB_CI_PART")
	ofParity := part != "" && !strings.HasPrefix(part, "rest")
	reader, events := io.Pipe()
	var testErr error
	go func() {
		defer events.Close()
		if ofParity {
			testErr = runParity(part, weights, os.Args[1:], events)
			return
		}
		var what []string
		if what, testErr = packages(part, weights); testErr == nil {
			testErr = runPackages(what, weights, os.Args[1:], events)
		}
	}()
	summary, gateErr := gate(reader, os.Stdout, allowed, part == "" || ofParity)
	io.Copy(os.Stdout, reader) // the rest after a decode error, and the end of the tests

	fmt.Println(summary)
	if path := os.Getenv("GITHUB_STEP_SUMMARY"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err := f.WriteString(summary); err != nil {
			return err
		}
	}
	if testErr != nil {
		testErr = fmt.Errorf("go test: %w", testErr)
	}
	return errors.Join(testErr, gateErr)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "paritygate:", err)
		os.Exit(1)
	}
}
