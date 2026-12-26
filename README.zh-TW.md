# AgentButler

[English](README.md) | 繁體中文

一個地方管理所有 AI coding agent 的 skills、MCP server 與 plugins。

## 目前狀態

- CLI（指令名稱 `aghub-cli`）：beta，版本 3.0.0-beta.1。
- 桌面版：還沒發布。要桌面版請用 [aghub 2.x](https://github.com/audichuang/aghub/releases)。

## 下載與執行

下面的指令固定下載 3.0.0-beta.1（beta 是 prerelease，沒有「latest」網址）。每個壓縮檔裡只有一個執行檔；[release 頁](https://github.com/audichuang/agentbutler/releases)的 `SHA256SUMS` 可核對。
需要系統的 `git`（連不到時會改用網頁下載 ZIP）。

### Windows（PowerShell 5.1 以上）

```powershell
# ARM64 的電腦把 x86_64 改成 aarch64
$zip = "$env:TEMP\aghub-cli.zip"
$dir = "$env:LOCALAPPDATA\Programs\aghub-cli"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
Invoke-WebRequest -UseBasicParsing -OutFile $zip https://github.com/audichuang/agentbutler/releases/download/v3.0.0-beta.1/aghub-cli-x86_64-pc-windows-msvc.zip
Expand-Archive -Force $zip $dir
& "$dir\aghub-cli.exe" --version
# 加進使用者的 PATH（新開的視窗生效）
[Environment]::SetEnvironmentVariable('Path', [Environment]::GetEnvironmentVariable('Path', 'User') + ";$dir", 'User')
```

### macOS

```sh
# Intel Mac 把 aarch64 改成 x86_64
curl -fLO https://github.com/audichuang/agentbutler/releases/download/v3.0.0-beta.1/aghub-cli-aarch64-apple-darwin.tar.gz
tar -xzf aghub-cli-aarch64-apple-darwin.tar.gz
mkdir -p ~/.local/bin && mv aghub-cli ~/.local/bin/
~/.local/bin/aghub-cli --version
```

release 說明若寫 macOS 執行檔未簽章，而檔案是用瀏覽器下載的，先跑 `xattr -d com.apple.quarantine aghub-cli`。

### Linux

```sh
# ARM64 把 x86_64 改成 aarch64
curl -fLO https://github.com/audichuang/agentbutler/releases/download/v3.0.0-beta.1/aghub-cli-x86_64-unknown-linux-gnu.tar.gz
tar -xzf aghub-cli-x86_64-unknown-linux-gnu.tar.gz
mkdir -p ~/.local/bin && mv aghub-cli ~/.local/bin/
~/.local/bin/aghub-cli --version
```

`~/.local/bin` 要在 `PATH` 裡。

## 跟 aghub 2.x 的關係

指令仍是 `aghub-cli`，讀寫的檔案和 aghub 2.x 相同（`~/.aghub`、各 agent 的設定與技能目錄、lock 檔、app data 目錄 `aghub`、系統 keyring 項目），裝上就接著用，不需要搬資料。跟 2.x 行為不同的地方見 [go/README.md](go/README.md)。

## 換回去

換回 2.x 的執行檔即可，資料不用動：macOS／Linux 用 `brew install audichuang/tap/aghub-cli`，或從 [audichuang/aghub 的 releases](https://github.com/audichuang/aghub/releases) 下載蓋過去。`PATH` 上有兩個 `aghub-cli` 時，用 `which -a aghub-cli`（Windows：`Get-Command aghub-cli -All`）確認跑的是哪一個。2.x 改 agent 清單時會丟掉 `"hints": false` 設定。

## git 被擋的網路

先跑 `aghub-cli doctor --network`，它會列出哪些下載方式可用與目前的 proxy。GitHub、GitLab、Gitea 的技能在 git 不通時會自動改下載 ZIP；完全不通時，用瀏覽器下載 repo 的 ZIP 再匯入：

```sh
aghub-cli -g source sync <owner/repo> --archive <file.zip> --install-missing --yes
```

## 來源

從 [audichuang/aghub](https://github.com/audichuang/aghub) 以 Go 重寫；aghub 本身 fork 自 [AkaraChen/aghub](https://github.com/AkaraChen/aghub)。MIT 授權。
