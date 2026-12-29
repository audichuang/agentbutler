package testhome

import (
	"bytes"
	"flag"
	"fmt"
	"os"
)

// ShrinkTestLog drops the repeated lines of the log in which a test binary tells
// go test what it looked at. go test keeps that log in the build cache for each
// version of the code: 120 MB a run, nearly all of it the same few stats. Call it
// after m.Run, which closes the file.
func ShrinkTestLog() {
	f := flag.Lookup("test.testlogfile")
	if f == nil || f.Value.String() == "" {
		return
	}
	file := f.Value.String()
	log, err := os.ReadFile(file)
	if err == nil {
		err = os.WriteFile(file, uniqueLines(log), 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "testhome: test log:", err)
		os.Remove(file) // half a log would let go test reuse a stale result; none turns caching off
	}
}

// uniqueLines keeps the first of equal lines in each working directory: a chdir
// changes what a relative name after it means.
func uniqueLines(log []byte) []byte {
	out := make([]byte, 0, 1<<20)
	seen := map[string]bool{}
	for line := range bytes.Lines(log) {
		if bytes.HasPrefix(line, []byte("chdir ")) {
			clear(seen)
		} else if seen[string(line)] {
			continue
		}
		seen[string(line)] = true
		out = append(out, line...)
	}
	return out
}
