// Command agentbutler is the Go port of the Rust aghub CLI.
package main

import (
	"os"
	"path/filepath"

	"github.com/audichuang/agentbutler/go/internal/cli"
)

func main() {
	cli.Program = filepath.Base(os.Args[0])
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
