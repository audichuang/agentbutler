# AgentButler

The Go build of aghub: manages the skills, MCP servers, sub-agents and plugins
of AI coding agents. It reads and writes the files the Rust build
(audichuang/aghub) does, so users go from one to the other and back.

- `go/`: `agentbutler`, the API server and their packages; layout and how it
  differs from Rust in [go/README.md](go/README.md).
- `go-desktop/`: the native desktop app, a module of its own.
- `skills/agentbutler/`: the skill users' agents read. It is part of the CLI's
  contract: a change of flags or behaviour changes it in the same commit.

## Rules

- The Rust CLI is the spec and its released binary the oracle. A difference is
  on purpose and listed in go/README.md, else it is a bug. The Rust sources are
  checked out into `rust/` by `bash go/ci/rust-repo.sh` at the commit of
  `go/ci/rust.pin`; never edit them there.
- The command is `agentbutler`, with no alias for the `aghub-cli` of aghub 2.x:
  both can be installed. Keep the data they share and what other programs know:
  `~/.aghub`, the `aghub` app data directory, `AGHUB_*` variables, keyring
  service names, lock file contents.
- The updater's public key and feed address (`go-desktop/shipped/`) are never
  changed: installed apps would refuse the next update.
- Tests write only into temp directories. Never touch the real home, `~/.aghub`,
  an agent's folders or the system keyring: give a program under test a
  temporary `HOME`, `XDG_*` and `AGHUB_DATA_DIR`. The native keyring tests run
  in CI only (`go/ci/native-keyring.sh`). The Windows parity suite uses the
  real profile and runs on disposable runners only.
- A new test must fail on a real regression. A skip is listed with its reason
  in `go/ci/parity-skips.txt`, or CI fails.
- Compare paths with `Same`, `Within` or `ResolveExisting` of
  `go/internal/paths`. Replace a user's file with `go/internal/atomicfile`,
  holding the mutation lock from before the read until after the write.
- Never commit secrets.

## Checks

From the root of the repository:

```sh
bash go/ci/rust-repo.sh
(cd go && test -z "$(gofmt -l .)" && go vet ./... && go test ./...)
(cd go-desktop && test -z "$(gofmt -l .)" && go vet ./... && go test ./...)
bunx oxfmt@0.78.0 --check .
node scripts/check-history-links.mjs && node scripts/check-agents-chain.mjs
actionlint
```

The parity tests skip without `AGHUB_ORACLE` (a released `aghub-cli` 2.x) and,
for the HTTP cases, `AGHUB_API_ORACLE`. `GOVULNCHECK_VERSION=v1.11.0 bash
go/ci/lint.sh` is CI's lint job.

## Issues, pull requests, releases

- On audichuang/agentbutler (`gh … -R audichuang/agentbutler`). A change is a
  branch and a pull request to `main` (`Closes #N`), merged when CI is green and
  the user has approved.
- A tag `v*` releases the CLI (`release-cli.yml`): only on a commit of `main`,
  and only when the user asks. Then set the version and the four checksums in
  `Formula/agentbutler.rb` of audichuang/homebrew-tap: no workflow does it.
- `scripts/sync-aghub.sh` merges later work on the Go code of audichuang/aghub.
