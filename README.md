# sessiond

Agent lifecycle hooks 與 session 檔案的憑證清理. `session-index` 在 Stop 時把當日 session 寫成一行索引, `redact` 在內容送給模型前遮蔽密碼與憑證, `scan` 清理已存檔的 session.

獨立 Go module(`github.com/bizshuk/sessiond`),import 框架層 `gosdk`(config/data dir) 與偵測規則 `securitysdk`。

## 用法 (Usage)

```bash
sessiond hook session-index [host]           # 當日 session 索引; host 是 hook parameter
sessiond install hook session-index          # dry-run 預覽 session-index.sh
sessiond install hook session-index --apply  # 寫入 config/hooks/session-index.sh
sessiond hook redact                         # 遮蔽 prompt 與 tool 輸出 (Claude Code)
sessiond install hook redact --apply         # 寫入 config/hooks/redact.sh, 並印出要加進 Claude Code 的設定
sessiond scan [session-id]                   # 列出含密碼或憑證的 session 檔案 (只報告)
sessiond scan --show                         # 同時列出尚未替換的值 (明文)
sessiond scan --show full                    # 連已替換的項目也列出
sessiond scan --apply                        # 就地替換成 [PASSWORD_1] 這類 placeholder
sessiond summarize <path>                    # 輸出單一 session (檔案或資料夾) 的 Markdown summary
sessiond move <session-id> <new-path>        # 預覽將 session 移到新專案路徑 (dry-run)
sessiond move <session-id> <new-path> --apply # 實際移動 session 並更新 cwd/project metadata
sessiond pause <hook>                        # 暫停一個 hook (session-index, redact)
sessiond resume <hook>                       # 恢復一個 hook
sessiond --version
```

子命令採 cobra 風格 (spf13/cobra). `hook` 失敗只寫 stderr, 回傳 nil, 避免非零 exit 擋住宿主 agent 的 Stop.

`pause <hook>` / `resume <hook>` 透過 gosdk `config --update` 寫入 `~/.config/superset/settings.json` 的 `sessiond.hooks.<hook>.paused`. 每個 hook 自己讀自己的 flag. `pause` 立即生效; paused 期間的事件被忽略, `resume` 不會重播.

具名 hook 的參數是命令列上 hook 名稱後面的 positional arguments, agent JSON 仍走 stdin. `session-index` 的參數是 host (`claude`, `grok`, `agy`, `antigravity`); 省略時有 `GROK_HOOK_EVENT` 記成 `grok`, 否則記成 `claude`. 安裝出的 `session-index.sh` 把 `"$@"` 原樣轉給 `sessiond hook session-index`. 要固定 host 就用 `sessiond install hook session-index --command '<line>' --apply`. 索引寫到 `~/.config/sessiond/data/<agent>/<agent>.<YYYY-MM-DD>.md`, 一行一個 session (`- <session_id> | <cwd> | <topic>`), 超過 30 天的檔案會刪除.

## 憑證清理 (Redaction)

偵測規則來自 [securitysdk](https://github.com/bizshuk/securitysdk) 的 `svc/redact`. 預設只處理 `credential` 與 `password`, 不處理 `pii`: 電話與 email 常是 session 的主題.

### `scan`

- 範圍: `claude`, `grok`, `antigravity`, `agy` 的 session 紀錄. `--days N` 是最近 N 天有變動的檔案 (預設 1, `0` = 全部), `--agent` 選 agent, `--only credential,password,pii` 選類別.
- 報告預設只有檔案與數量. `--show` 在每個檔案下列出 placeholder, 尚未替換的值 (明文) 與可能的 key 名稱 (由值前面的文字或 JSON key 推測, 推不出就不顯示), 用來確認誤判. `--show full` 另外列出已替換的項目: 這次 `--apply` 替換的仍有原值, 先前替換的只剩 placeholder 與 key 名稱; 請在自己的 terminal 執行, 由 agent 執行會把值寫進它的 session. 有檔案處理失敗時 exit 1.
- `--apply` 不可復原, 也不留備份, 因為備份會留下同一批憑證.
- 整個 session 最近 10 分鐘有寫入就跳過, 標成 `skipped: in use`; 結束後再跑一次.
- 只改含憑證的字串, 其他位元組, 檔案時間與權限不變. 圖片與簽章不檢查.

### `hook redact`

| 事件 | 行為 |
| :--- | :--- |
| `PostToolUse` | tool 輸出中的值換成 placeholder 後才給模型. 磁碟上的檔案不變 |
| `UserPromptSubmit` | Claude Code 的 hook 不能改寫 prompt, 所以擋下不送, 並顯示遮蔽後的版本供重送 |

涵蓋不到的部分:

- 執行失敗的指令輸出 (`PostToolUseFailure` 不能改寫), prompt 附加的檔案或圖片, 模型自己寫進指令的值.
- 被擋下的 prompt 仍留在本機 transcript, 由 `scan --apply` 清理.
- hook 出錯或逾時時內容照常送出, 錯誤寫到 stderr.
- 其他 agent (Grok, `agy`) 沒有接上.

## 開發 (Dev)

```bash
go test ./...
go build -o ~/.local/bin/sessiond .
```
