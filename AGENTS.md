# AgentButler

The Go build of aghub: manages the skills, MCP servers, sub-agents and plugins
of AI coding agents. Skill masters live under `.agentbutler` in the home or project root.

- `go/`: `agentbutler`, the API server and their packages; layout and how it
  differs from Rust in [go/README.md](go/README.md).
- `go-desktop/`: the native desktop app, a module of its own. Its look follows
  [DESIGN.md](DESIGN.md): read it before a change to a screen, and go through its
  checklist on real screenshots after.
- `skills/agentbutler/`: the skill users' agents read. It is part of the CLI's
  contract: a change of flags or behaviour changes it in the same commit.

## Rules

- The Rust CLI is the spec and its released binary the oracle. A difference is
  on purpose and listed in go/README.md, else it is a bug. The Rust sources are
  checked out into `rust/` by `bash go/ci/rust-repo.sh` at the commit of
  `go/ci/rust.pin`; never edit them there.
- The command is `agentbutler`, with no alias for the `aghub-cli` of aghub 2.x:
  both can be installed. Keep the data they share and what other programs know:
  the `aghub` app data directory, `AGHUB_*` variables, keyring
  service names, lock file contents.
- The desktop app is AgentButler, apart from aghub's in name, identifier, folders,
  version and updates. From 0.1.6 on the updater's public key and feed address
  (`go-desktop/shipped/`) are never changed: installed apps would refuse the next
  update.
- Tests write only into temp directories. Never touch the real home, `~/.agentbutler`, `~/.aghub`,
  an agent's folders or the system keyring: give a program under test a
  temporary `HOME`, `XDG_*` and `AGHUB_DATA_DIR`. The native keyring tests run
  in CI only (`go/ci/native-keyring.sh`). The Windows parity suite uses the
  real profile and runs on disposable runners only.
- The same for a program run by hand, in a review or an acceptance check:
  `env -i` with `PATH` and those variables. With only `HOME` changed, an
  inherited `CODEX_HOME` once put a link into the real Codex folder. No variable
  hides the system keyring, so run nothing that stores a credential. On Windows
  `HOME` moves nothing: Go tests go through `go/internal/testhome`, those of
  `go-desktop/` through `go/server/servertest`.
- `env -i` is for the built program, not for `go`: the tests make their own home,
  and with a new `HOME` or `TMPDIR` each time the test cache never hits.
- `go test` reruns what changed by itself; `-count=1` is only to repeat an
  unchanged test that is flaky. While editing, test the packages you touch: one
  line added to `go-desktop/internal/logic` stores 300 MB more under `./...`. Of
  `internal/parity` run the tests you touched with `-run`; CI runs all of it.
- A new test must fail on a real regression. A skip is listed with its reason
  in `go/ci/parity-skips.txt`, or CI fails.
- To turn a test green, do not set a variable users do not have, widen a
  comparison or turn an assertion into a note; where it cannot be avoided, list
  each in the pull request. A test of a fault first proves the fault happened.
- Before a user's file is deleted or replaced, what cannot be read, hashed or
  proven to be ours counts as edited and stays. Check the very list that is
  deleted, and let a preview call the check the write uses.
- A command that a message tells people to run has a test that runs it as
  printed, from the state that prints it, until what they wanted works.
- After a change to proxies, blocked git or downloads, report apart what the
  simulation passed and what no real machine has run.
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
bunx oxfmt@0.78.0 --check . && bunx oxlint@1.99.0 --deny-warnings .
node scripts/check-history-links.mjs && node scripts/check-agents-chain.mjs
actionlint
```

The parity tests skip without `AGHUB_ORACLE` (a released `aghub-cli` 2.x) and,
for the HTTP cases, `AGHUB_API_ORACLE`. `GOVULNCHECK_VERSION=v1.11.0 bash
go/ci/lint.sh` is CI's lint job.

A pull request runs what takes minutes. The slow rest runs on `main` by schedule:
strict Windows, blocked networks, accessibility and Windows on ARM every day,
Chinese input every week (over an hour, not stuck). A red one opens an issue: a bug
to fix first. A job of a pull request that takes over about 10 minutes is split
(`AGHUB_CI_PART`; a slow new test gets a line in `go/ci/parity-weights.txt`) or moved
to the schedule, end-to-end suites first; a new schedule is also listed in
`scheduled-failure.yml`. [Why](docs/history/tooling.md#go-ci-wall-time).

## Issues, pull requests, releases

- On audichuang/agentbutler (`gh … -R audichuang/agentbutler`). A change is a
  branch and a pull request to `main` (`Closes #N`), merged when CI is green.
- A bug fix is merged and released as the next patch version without asking, as soon
  as CI is green: studies and clean-up that change nothing for users come after it. A new
  or removed feature and a changed file format need the user's approval first.
- A tag `v*` releases the CLI and the desktop app with one version
  (`release-cli.yml`, [how](go-desktop/ci/release/README.md)): only on a commit of
  `main`. When it is out, run `scripts/update-tap.sh <version>` for Homebrew: no
  workflow does it.
