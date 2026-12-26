# AgentButler

English | [繁體中文](README.zh-TW.md)

One place to manage the skills, MCP servers and plugins of all your AI coding agents.

## State

- CLI (the command is `aghub-cli`): beta, version 3.0.0-beta.1.
- Desktop app: not released yet. For a desktop app use [aghub 2.x](https://github.com/audichuang/aghub/releases).

## Download and run

The commands below fetch 3.0.0-beta.1 (a beta is a prerelease, so there is no "latest" address). Each archive holds one program; `SHA256SUMS` on the [release page](https://github.com/audichuang/agentbutler/releases) lists them.
It needs the system's `git` (where git cannot connect, it downloads a ZIP over the web instead).

### Windows (PowerShell 5.1 or later)

```powershell
# On an ARM64 machine, x86_64 becomes aarch64
$zip = "$env:TEMP\aghub-cli.zip"
$dir = "$env:LOCALAPPDATA\Programs\aghub-cli"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
Invoke-WebRequest -UseBasicParsing -OutFile $zip https://github.com/audichuang/agentbutler/releases/download/v3.0.0-beta.1/aghub-cli-x86_64-pc-windows-msvc.zip
Expand-Archive -Force $zip $dir
& "$dir\aghub-cli.exe" --version
# add it to your PATH (takes effect in new windows)
[Environment]::SetEnvironmentVariable('Path', [Environment]::GetEnvironmentVariable('Path', 'User') + ";$dir", 'User')
```

### macOS

```sh
# On an Intel Mac, aarch64 becomes x86_64
curl -fLO https://github.com/audichuang/agentbutler/releases/download/v3.0.0-beta.1/aghub-cli-aarch64-apple-darwin.tar.gz
tar -xzf aghub-cli-aarch64-apple-darwin.tar.gz
mkdir -p ~/.local/bin && mv aghub-cli ~/.local/bin/
~/.local/bin/aghub-cli --version
```

If the release notes say the macOS programs are unsigned and you downloaded one with a browser, run `xattr -d com.apple.quarantine aghub-cli` first.

### Linux

```sh
# On ARM64, x86_64 becomes aarch64
curl -fLO https://github.com/audichuang/agentbutler/releases/download/v3.0.0-beta.1/aghub-cli-x86_64-unknown-linux-gnu.tar.gz
tar -xzf aghub-cli-x86_64-unknown-linux-gnu.tar.gz
mkdir -p ~/.local/bin && mv aghub-cli ~/.local/bin/
~/.local/bin/aghub-cli --version
```

`~/.local/bin` has to be on your `PATH`.

## Coming from aghub 2.x

The command is still `aghub-cli`, and it reads and writes the same files as aghub 2.x (`~/.aghub`, each agent's config and skill folders, the lock files, the `aghub` app data directory, the keyring items), so there is nothing to move. Where it behaves differently from 2.x is listed in [go/README.md](go/README.md).

## Going back

Put the 2.x program back; the data stays as it is: `brew install audichuang/tap/aghub-cli` on macOS and Linux, or a download from the [releases of audichuang/aghub](https://github.com/audichuang/aghub/releases). With two `aghub-cli` on your `PATH`, `which -a aghub-cli` (Windows: `Get-Command aghub-cli -All`) shows which one runs. 2.x drops the `"hints": false` setting when it changes the managed agents.

## Networks where git is blocked

Run `aghub-cli doctor --network`: it shows which ways of downloading work and which proxy is in use. Skills from GitHub, GitLab and Gitea are fetched as a ZIP by themselves when git cannot connect. When nothing works, download the repository ZIP in a browser and import it:

```sh
aghub-cli -g source sync <owner/repo> --archive <file.zip> --install-missing --yes
```

## Origin

Rewritten in Go from [audichuang/aghub](https://github.com/audichuang/aghub), itself a fork of [AkaraChen/aghub](https://github.com/AkaraChen/aghub). MIT licensed.
