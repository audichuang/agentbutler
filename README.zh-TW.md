# AgentButler

[English](README.md) | 繁體中文

一個地方管理所有 AI coding agent 的 skills、MCP server 與 plugins。

## 桌面版

下面的連結永遠是最新版，其他檔案在 [release 頁](https://github.com/audichuang/agentbutler/releases)。

各平台桌面版都附同版本的 CLI，兩者一起更新。只需要 CLI 可以[單獨安裝](#命令列)。

macOS（裝在 /Applications 或 ~/Applications）和 Linux（.deb 或 .rpm）第一次開啟桌面版時，如果登入 shell 找不到 `agentbutler`，App 會在 `~/.local/bin/agentbutler` 建立連結，保留原有檔案。若 PATH 沒包含 `~/.local/bin`，請將它加入。AppImage 在 CLI 參數前加 `--cli`，Windows 免安裝版則執行 `bin\agentbutler.exe`。

- macOS 13 以上、Apple 晶片：[AgentButler_aarch64.dmg](https://github.com/audichuang/agentbutler/releases/latest/download/AgentButler_aarch64.dmg)，或 `brew install --cask audichuang/tap/agentbutler-app`
- Windows（x64）：[AgentButler_x64-setup.exe](https://github.com/audichuang/agentbutler/releases/latest/download/AgentButler_x64-setup.exe)。只裝給目前的使用者、不需要系統管理員，並附上 `agentbutler` 指令。
- Linux（x64），要有 GTK 4.14 以上（例如 Ubuntu 24.04）：release 頁的 `.deb`、`.rpm` 或 `.AppImage`。套件裝好後用 `agentbutler-desktop` 啟動。

macOS 與 Windows 版在「設定 → 應用程式」自己更新；Linux 版與 Windows 免安裝 zip 要自己下載新版。

## 命令列

指令名稱是 `agentbutler`，版本和桌面版相同。下面的指令都下載最新版。每個壓縮檔裡只有一個執行檔；[release 頁](https://github.com/audichuang/agentbutler/releases)的 `SHA256SUMS` 可核對。
需要系統的 `git`（連不到時會改用網頁下載 ZIP）。

### Homebrew（macOS 與 Linux）

```sh
brew install audichuang/tap/agentbutler
```

### Windows（PowerShell 5.1 以上）

```powershell
# ARM64 的電腦把 x86_64 改成 aarch64
$zip = "$env:TEMP\agentbutler.zip"
$dir = "$env:LOCALAPPDATA\Programs\agentbutler"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
Invoke-WebRequest -UseBasicParsing -OutFile $zip https://github.com/audichuang/agentbutler/releases/latest/download/agentbutler-x86_64-pc-windows-msvc.zip
Expand-Archive -Force $zip $dir
& "$dir\agentbutler.exe" --version
# 加進使用者的 PATH（新開的視窗生效）
[Environment]::SetEnvironmentVariable('Path', [Environment]::GetEnvironmentVariable('Path', 'User') + ";$dir", 'User')
```

之後更新執行 `agentbutler self-update`（0.1.5 起；macOS、Linux 也能用，Homebrew 裝的用 `brew upgrade`）。在終端機使用時，有新版會提示，一天最多一次。

### macOS

```sh
# Intel Mac 把 aarch64 改成 x86_64
curl -fLO https://github.com/audichuang/agentbutler/releases/latest/download/agentbutler-aarch64-apple-darwin.tar.gz
tar -xzf agentbutler-aarch64-apple-darwin.tar.gz
mkdir -p ~/.local/bin && mv agentbutler ~/.local/bin/
~/.local/bin/agentbutler --version
```

release 說明若寫 macOS 執行檔未簽章，而檔案是用瀏覽器下載的，先跑 `xattr -d com.apple.quarantine agentbutler`。

### Linux

```sh
# ARM64 把 x86_64 改成 aarch64
curl -fLO https://github.com/audichuang/agentbutler/releases/latest/download/agentbutler-x86_64-unknown-linux-gnu.tar.gz
tar -xzf agentbutler-x86_64-unknown-linux-gnu.tar.gz
mkdir -p ~/.local/bin && mv agentbutler ~/.local/bin/
~/.local/bin/agentbutler --version
```

`~/.local/bin` 要在 `PATH` 裡。

### 想打短一點

想打 `agb` 就自己做一個。Windows（cmd 與 PowerShell 都能用，不需要 profile），照上面步驟裝完後在同一個視窗執行：`Set-Content -Encoding ascii "$dir\agb.cmd" '@"%~dp0agentbutler.exe" %*'`。macOS／Linux：`ln -s agentbutler ~/.local/bin/agb`，此時 `--help` 的用法行會顯示 `agb`。

## 和 aghub 2.x 並存

桌面版有自己的名稱、安裝位置與設定，aghub 的桌面版可以留著。兩者都會開 `aghub://` 連結：Windows 與 Linux 由最後啟動的那個接，macOS 由系統決定。

AgentButler 把全域技能存放在 `~/.agentbutler/<名稱>`，專案技能存放在 `<專案根目錄>/.agentbutler/<名稱>`。**從使用 `.aghub` 的舊版升級前**，請先備份技能。新版不會自動搬移技能或修改既有連結，需要自行搬移並重新指定連結。兩版仍共用 lock 檔和各 agent 的技能目錄，請避免交替管理同一批技能。

寫著 `aghub-cli` 的指令稿照舊跑 2.x（macOS／Linux 用 `brew install audichuang/tap/aghub-cli`，或從 [audichuang/aghub 的 releases](https://github.com/audichuang/aghub/releases) 下載）。`agentbutler` 跟 2.x 行為不同的地方見 [go/README.md](go/README.md)。2.x 改 agent 清單時會丟掉 `"hints": false` 設定。

## git 被擋的網路

先跑 `agentbutler doctor --network`，它會列出哪些下載方式可用與目前的 proxy。GitHub、GitLab、Gitea 的技能在 git 不通時會自動改下載 ZIP；完全不通時，用瀏覽器下載 repo 的 ZIP 再匯入：

```sh
agentbutler -g source sync <owner/repo> --archive <file.zip> --install-missing --yes
```

## 來源

從 [audichuang/aghub](https://github.com/audichuang/aghub) 以 Go 重寫；aghub 本身 fork 自 [AkaraChen/aghub](https://github.com/AkaraChen/aghub)。MIT 授權。
