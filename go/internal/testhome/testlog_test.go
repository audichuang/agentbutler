package testhome

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

func TestShrinkTestLog(t *testing.T) {
	file := filepath.Join(t.TempDir(), "testlog.txt")
	log := "# test log\ngetenv HOME\nstat a\nstat a\ngetenv HOME\nopen a\nchdir /x\nstat a\nstat a\n"
	if err := os.WriteFile(file, []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
	f := flag.Lookup("test.testlogfile")
	old := f.Value.String()
	defer f.Value.Set(old)
	f.Value.Set(file)
	ShrinkTestLog()
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// a after the chdir is another file, so it stays.
	if want := "# test log\ngetenv HOME\nstat a\nopen a\nchdir /x\nstat a\n"; string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
