//go:build testhooks

package main

import "github.com/audichuang/agentbutler/go/internal/testhome"

// The Rust CLI's own tests (ci/rust-cli-tests.sh) are about its roster, where each
// agent has a skills folder of its own.
func init() { testhome.SplitFolders() }
