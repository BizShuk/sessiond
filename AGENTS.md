# CLAUDE.md — sessiond 技術脈絡 (Technical Context)

獨立 Go module `github.com/bizshuk/sessiond`，Go `1.26.12`。
以 `gosdk` 取得 config/data 目錄。

## 結構 (Structure)

```text
sessiond/
├── main.go              # composition root：config.Default + RootCmd
├── cmd/                 # cobra 命令 (hook / install / pause / resume / scan)
├── config/              # gosdk config 整合 + Settings struct
├── svc/
│   ├── hook/            # hook registry；session-index 寫當日索引, redact 遮蔽 prompt 與 tool 輸出
│   ├── sanitize/        # 遮蔽 text / JSON / JSONL, 只改含憑證的字串
│   └── scan/            # 找出各 agent 的 session 檔案並就地替換
├── docs/session/        # session 儲存契約文件
└── plans/
```

## 分層規則 (Layering)

```text
cmd  →  hook registry  →  session-index | redact  →  sanitize
cmd  →  scan  →  sanitize  →  securitysdk/svc/redact
```

- 新增 hook 在 `svc/hook` 註冊 `Run` 與 `Install`。
- `pause` / `resume` 只寫 `sessiond.hooks.<hook>.paused`。

## 關鍵決策 (Key Decisions)

- `hook 永遠 exit 0`：失敗只寫 stderr。非零 exit code（特別是 `exit 2`）
  會 block Claude 的 `Stop` 事件。
- `pause/resume 寫在 app-level 設定`：`~/.config/superset/settings.json`
  的 `sessiond.hooks.<hook>.paused` 只停該 hook。

- `scan 預設只報告`：`--apply` 不可復原且不留備份, 所以由使用者明確指定。
- `scan 不碰使用中的 session`：agent 會持續 append, 替換檔案會遺失新內容。
- `偵測規則只在 securitysdk`：誤判或漏抓到 `platform/securitysdk` 修, 這裡不加規則。

## 輸出契約 (Storage Contract)

`session-index` 寫到 `~/.config/sessiond/data/<agent>/<agent>.<YYYY-MM-DD>.md`。

## 開發 (Dev)

```bash
go test ./...
go build -o ~/.local/bin/sessiond .
```

`gosdk` 未 tag 前走本地 checkout（`replace` 指向本機路徑），
發佈前務必確認 `go.mod` 的 replace 已移除。

## 已知陷阱 (Gotchas)

- `gosdk` 的 `config.Default(...)` 沒呼叫時，viper 取到的是空字串而非錯誤；
  新增子命令若讀設定拿到空值，先確認 composition root 有初始化。
- `install hook` 預設 dry-run；`--apply` 才寫入 script。
