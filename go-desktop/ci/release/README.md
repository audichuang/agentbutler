# 發布

推 tag `v*` 就由 `release-cli.yml` 一次發布 CLI 與桌面版，版本都來自 tag。帶 `-` 的 tag（`v0.2.0-rc.1`）是 prerelease，
不會成為 latest，更新器與 `self-update` 都不會抓到。

| 步驟    | 做什麼                                                                                                                                                                                   |
| ------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Tests   | `go.yml`。`go/` 與 `go.yml` 內容相同的 commit 已經跑綠過（通常就是 PR）時，只跑 PR 沒跑的 macOS 與 Windows 記憶體測試，否則整套跑；都和 Build 同時。其他測試在 PR 與每日排程跑，發版不等 |
| Build   | 先看版本格式與下表的 secret，缺任何一個就失敗並列出名稱。`main.go` 在各系統打包桌面版；`go/ci/build.sh`、`pack.sh` 在另外兩台交叉編譯 CLI 與 `aghub-api`                                 |
| Sign    | `main.go -finish` 簽兩個更新檔、寫 `latest.json`、複製不帶版本的檔名；再產生 `SHA256SUMS`                                                                                                |
| Check   | `check/` 看整組檔案：名稱、格式、CPU、版本、簽章、`latest.json`、`SHA256SUMS`、大小。要 7-Zip 24.01 以上                                                                                 |
| Start   | 和 Sign、Check 同時跑：`smoke.sh` 在六種系統解開壓縮檔、啟動 CLI 與 API；macOS 另驗 dmg 的簽章，Ubuntu 另裝 `.deb` 並開啟它與 AppImage 的視窗                                            |
| Publish | `gh release create` 先把全部檔案傳到 draft 再公開，所以 `latest.json` 不會比它指到的檔案早出現                                                                                           |

Build 到 Start 是 `go-release.yml`。動到它們的 PR 會用當次產生、用完就丟的金鑰跑一遍，不碰 secret、不發布。
手動執行並勾 `real_signing`，會用正式金鑰簽章與公證，但不發布：設好 secret 後，推 tag 前先跑一次。

更新器的測試（`go-desktop-upgrade.yml`）不在發布流程裡：它在動到更新器或打包的 PR 與 `main` 上跑，推 tag 前確認那個 commit 是綠的。

## Secret

| 名稱                                                    | 內容                                                     |
| ------------------------------------------------------- | -------------------------------------------------------- |
| `TAURI_SIGNING_PRIVATE_KEY`                             | `shipped/updater.json` 那把公鑰的私鑰，沒有密碼          |
| `APPLE_CERTIFICATE`、`APPLE_CERTIFICATE_PASSWORD`       | Developer ID Application 憑證，`.p12` 的 base64 與其密碼 |
| `APPLE_API_KEY_P8`、`APPLE_API_KEY`、`APPLE_API_ISSUER` | 公證用的 App Store Connect API 金鑰、金鑰 ID、issuer ID  |

私鑰遺失就再也發不出已安裝的 App 會接受的更新。

## 檢查已發布的版本

公鑰取自 `shipped/updater.json`：

```bash
gh release download v0.1.6 -R audichuang/agentbutler -D /tmp/set
cd go-desktop && go run ./ci/release/check -version 0.1.6 -dir /tmp/set
```

更新器不會降版：要撤回就發一個版本更高的。
