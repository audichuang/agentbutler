# AgentButler

English | [繁體中文](README.zh-TW.md)

One place to manage the skills, MCP servers and plugins of all your AI coding agents.

## Desktop app

These links always lead to the newest one; every other file is on the [release page](https://github.com/audichuang/agentbutler/releases).

Every desktop download includes the same version of the CLI. Update them together. For the CLI alone, use the [command line downloads](#command-line).

On macOS (/Applications or ~/Applications) and Linux (.deb or .rpm), open the installed app once. If your login shell has no `agentbutler`, the app links its copy at `~/.local/bin/agentbutler` without replacing existing files. Add `~/.local/bin` to PATH if needed. With an AppImage, pass `--cli` before the CLI arguments. In the portable Windows zip, run `bin\agentbutler.exe`.

- macOS 13 or later on Apple silicon: [AgentButler_aarch64.dmg](https://github.com/audichuang/agentbutler/releases/latest/download/AgentButler_aarch64.dmg), or `brew install --cask audichuang/tap/agentbutler-app`
- Windows (x64): [AgentButler_x64-setup.exe](https://github.com/audichuang/agentbutler/releases/latest/download/AgentButler_x64-setup.exe). It installs for you alone, needs no administrator, and brings the `agentbutler` command.
- Linux (x64) with GTK 4.14 or later, such as Ubuntu 24.04: the `.deb`, `.rpm` or `.AppImage` of the release page. The packages start it as `agentbutler-desktop`.

On macOS and Windows it updates itself (Settings → Application). On Linux, and with the portable Windows zip, download the new one.

## Command line

The command is `agentbutler`, with the version of the desktop app. The commands below fetch the newest one. Each archive holds one program; `SHA256SUMS` on the [release page](https://github.com/audichuang/agentbutler/releases) lists them.
It needs the system's `git` (where git cannot connect, it downloads a ZIP over the web instead).

### Homebrew (macOS and Linux)

```sh
brew install audichuang/tap/agentbutler
```

### Windows (PowerShell 5.1 or later)

```powershell
# On an ARM64 machine, x86_64 becomes aarch64
$zip = "$env:TEMP\agentbutler.zip"
$dir = "$env:LOCALAPPDATA\Programs\agentbutler"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
Invoke-WebRequest -UseBasicParsing -OutFile $zip https://github.com/audichuang/agentbutler/releases/latest/download/agentbutler-x86_64-pc-windows-msvc.zip
Expand-Archive -Force $zip $dir
& "$dir\agentbutler.exe" --version
# add it to your PATH (takes effect in new windows)
[Environment]::SetEnvironmentVariable('Path', [Environment]::GetEnvironmentVariable('Path', 'User') + ";$dir", 'User')
```

To update it later, run `agentbutler self-update` (from 0.1.5 on; also on macOS and Linux, while a Homebrew copy takes `brew upgrade`). At a terminal it tells you of a new version, at most once a day.

### macOS

```sh
# On an Intel Mac, aarch64 becomes x86_64
curl -fLO https://github.com/audichuang/agentbutler/releases/latest/download/agentbutler-aarch64-apple-darwin.tar.gz
tar -xzf agentbutler-aarch64-apple-darwin.tar.gz
mkdir -p ~/.local/bin && mv agentbutler ~/.local/bin/
~/.local/bin/agentbutler --version
```

If the release notes say the macOS programs are unsigned and you downloaded one with a browser, run `xattr -d com.apple.quarantine agentbutler` first.

### Linux

```sh
# On ARM64, x86_64 becomes aarch64
curl -fLO https://github.com/audichuang/agentbutler/releases/latest/download/agentbutler-x86_64-unknown-linux-gnu.tar.gz
tar -xzf agentbutler-x86_64-unknown-linux-gnu.tar.gz
mkdir -p ~/.local/bin && mv agentbutler ~/.local/bin/
~/.local/bin/agentbutler --version
```

`~/.local/bin` has to be on your `PATH`.

### Shorter to type

To type `agb` instead, make it yourself. Windows (works in cmd and PowerShell, needs no profile), after the steps above in the same window: `Set-Content -Encoding ascii "$dir\agb.cmd" '@"%~dp0agentbutler.exe" %*'`. macOS and Linux: `ln -s agentbutler ~/.local/bin/agb`; the usage lines of `--help` then say `agb`.

## Next to aghub 2.x

The desktop app has a name, a folder and settings of its own, so aghub's can stay installed. Both open `aghub://` links: on Windows and Linux the one started last gets them, on macOS the system picks.

AgentButler stores global skills in `~/.agentbutler/<name>` and project skills in `<root>/.agentbutler/<name>`. Agents get a link: one in `.agents/skills` for all that read that folder (Codex, Antigravity, Cursor and most others), and one of their own for the few that do not, such as Claude Code. **Before upgrading** from a build that used `.aghub`, back up your skills and plan to move them and retarget the agent links yourself. There is no automatic migration. The lock files and agent folders are still shared, so avoid managing the same skills with both versions.

Scripts that say `aghub-cli` keep running 2.x (`brew install audichuang/tap/aghub-cli` on macOS and Linux, or the [releases of audichuang/aghub](https://github.com/audichuang/aghub/releases)). Where `agentbutler` behaves differently from 2.x is listed in [go/README.md](go/README.md). 2.x drops the `"hints": false` setting when it changes the managed agents.

## Networks where git is blocked

Run `agentbutler doctor --network`: it shows which ways of downloading work and which proxy is in use. Skills from GitHub, GitLab and Gitea are fetched as a ZIP by themselves when git cannot connect. When nothing works, download the repository ZIP in a browser and import it:

```sh
agentbutler -g source sync <owner/repo> --archive <file.zip> --install-missing --yes
```

## Origin

Rewritten in Go from [audichuang/aghub](https://github.com/audichuang/aghub), itself a fork of [AkaraChen/aghub](https://github.com/AkaraChen/aghub). MIT licensed.
