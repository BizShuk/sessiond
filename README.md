# sessiond

跨 agent session 摘要 ingestor。由 `Claude Code` 與 `Codex` 的 lifecycle hook 觸發,
把每個 turn 濃縮成一行摘要,append 到 per-session JSONL,供 `superset` VSCode side panel 讀取。

獨立 Go module(`github.com/bizshuk/sessiond`),import 框架層 `gosdk`(config/data dir)。
有 provider 對應的 API key 時透過 `agentsdk` provider registry 呼叫 LLM 摘要(預設 provider `minimax`、model `MiniMax-M3`)，否則使用零成本
heuristic(取 user prompt)。換 provider 只需改 `sessiond.summarizer.provider` 與 `sessiond.summarizer.model`，不需改 code。

## 用法 (Usage)

```bash
sessiond hook <claude|codex>                 # 摘要 ingestor, 讀 stdin JSON, exit 0
sessiond hook session-index [host]           # 當日 session 索引; host 是 hook parameter
sessiond install                             # dry-run 預覽 summarize 的 project hook
sessiond install --apply                     # 寫入 Claude / Codex 的 summarize hook
sessiond install hook session-index          # dry-run 預覽 session-index.sh
sessiond install hook session-index --apply  # 寫入 config/hooks/session-index.sh
sessiond uninstall                           # dry-run 預覽要移除的 summarize hooks
sessiond uninstall --apply                   # 備份後只移除 sessiond-owned hooks
sessiond pause <hook>                        # 暫停一個 hook (summarize | session-index)
sessiond resume <hook>                       # 恢復一個 hook
sessiond --version
```

子命令採 cobra 風格(spf13/cobra)。`hook` 永遠 `exit 0`，任何錯誤只 log stderr；
LLM rate limit 是例外的等待路徑，會 pause 1 分鐘後重試。

hook 是 best-effort：不會因 ingestion error 回傳非零 exit code（`exit 2` 會 block Claude 的
Stop）。但為了不丟失 rate-limited LLM event，HTTP 429 會讓目前 hook 同步等待後再處理。

`pause <hook>` / `resume <hook>` 透過 gosdk `config --update` 寫入 `~/.config/superset/settings.json` 的 `sessiond.hooks.<hook>.paused`。每個 hook 自己讀自己的 flag。這與 project `.claude/settings.json` / `.codex/config.toml` 的 hook wiring 分離。`pause` 立即生效且不 flush 既有 session; paused 期間的事件被忽略, `resume` 不會重播。Claude paused hook 保持空 stdout, Codex 仍回覆 `{"continue": true}`。

具名 hook 的參數是命令列上 hook 名稱後面的 positional arguments, agent JSON 仍走 stdin。`session-index` 的參數是 host (`claude`, `grok`, `agy`, `antigravity`); 省略時有 `GROK_HOOK_EVENT` 記成 `grok`, 否則記成 `claude`。安裝出的 `session-index.sh` 把 `"$@"` 原樣轉給 `sessiond hook session-index`。要固定 host 就用 `sessiond install hook session-index --command '<line>' --apply`。索引寫到 `~/.config/sessiond/data/<agent>/<agent>.<YYYY-MM-DD>.md`, 一行一個 session (`- <session_id> | <cwd> | <topic>`), 超過 30 天的檔案會刪除。

## 輸出契約 (Storage contract)

```tree
~/.config/superset/data/sessions/<%2F-encoded-workspace>/<session_id>.jsonl
```

- 第一行 `{"type":"meta",...}`:agent / session_id / workspace_path / title / resume / schema_version。
- 其餘每行 `{"type":"turn",...}`:index / event / user / summary / source / status / at / token_count。
- `Sync` 冪等:重複 hook 觸發(Stop、SubagentStop、retry)只 append 新 turn,不重複、不重寫 meta。
- workspace 以 `%2F` 可逆編碼為`單一目錄段`(Grok 風格),一次 readdir 即列出該 workspace 所有 session。

## 觸發機制 (Hook wiring)

兩家都是 `JSON-over-stdin`。`install` 註冊:

| Agent | 設定檔 | events |
| --- | --- | --- |
| Claude | `<git-root>/.claude/settings.json` (`hooks`) | `Stop` / `StopFailure` / `TaskCompleted` |
| Codex | `<git-root>/.codex/config.toml` (`[[hooks.*]]`) | `Stop` / `SubagentStop` |

`install` / `uninstall` 從目前 working directory 解析 Git root；在 repository 子目錄執行仍寫入 root，worktree 使用該 worktree root。非 Git 目錄則以目前目錄為 project root。Claude 固定使用可提交共享的 `.claude/settings.json`，不另建 local scope；設定 precedence 為 managed → CLI → local project → shared project → user。Codex project hooks 僅在 trusted project 生效，且支援狀態依 installed Codex version 而異。

舊版寫入 `~/.claude/settings.json` / `~/.codex/config.toml` 的 user-level hooks 不會自動遷移或刪除；確認 project hooks 正常後，再從舊 backup 復原或手動精確移除 legacy sessiond entries。

`uninstall` 預設只預覽；加 `--apply` 後才修改設定。它只移除 sessiond 自己的 command entries / marker block，保留其他 hooks、設定、TOML 註解與 symlink。每次實際修改前會在原檔旁建立 `.bak.<timestamp>`；需要手動復原時，把最新 backup 複製回原路徑即可。設定無 sessiond hook 時為 no-op；JSON、marker 或 hook 結構 malformed / ambiguous 時會 fail closed，不寫入任何內容。

hook payload 提供 `session_id` / `transcript_path` / `cwd` / `hook_event_name`;實際 turn 內容一律
`從 transcript 檔重讀`(source of truth),不依賴 payload 文字。

- Claude turn 來源:transcript JSONL 的真實 user prompt + `end_turn`/`stop_sequence` final response；
  tool call/result 與中間文字不進摘要，`message.usage` 依 response ID 去重後加總成 `token_count`。
- Codex turn 來源:rollout JSONL 的 `user_message` + `task_complete.last_agent_message`（fallback 為 final-phase
  `agent_message`）；tool call/result 與 commentary 不進摘要，逐筆 `last_token_usage.total_tokens` 加總成 `token_count`。

摘要 LLM 每次只收到清洗後的 user prompt 與 final response（各截 3000 字）；`token_count` 直接從上游
usage 記錄計算，不會送入摘要 LLM。

## 開發 (Dev)

```bash
go test ./...     # ingest parser + store 冪等 純函式測試
go build -o ~/.local/bin/sessiond .
```

`replace github.com/bizshuk/gosdk => /Users/shuk/projects/tmp/gosdk`(gosdk 未 tag 前走本地 checkout)。

## 摘要後端 (Summarizer)

預設用 heuristic(取 user prompt);`sessiond.summarizer.provider` 設成非 heuristic 時，若對應 provider 的 API key env 已設就會切到 LLM，沒設就降級 heuristic。
非 rate-limit 的失敗、逾時或空回覆自動降級 heuristic。新增 turns 以 FIFO queue 依序摘要；
HTTP 429 時保留 queue head、pause 固定 1 分鐘後重試，後續 event 不會越過它。若等待期間
process context 被取消，本批不寫入 store，下一次 hook 會從 transcript 與既有 turn count
重新取得未完成 events。

切換 provider（以預設的 `minimax` 為例）：

1. `sessiond.summarizer.provider: minimax` — agentsdk registry 名稱
2. `sessiond.summarizer.model: MiniMax-M3` — 該 provider catalog 內的 model id
3. 設對應的 API key env（minimax → `MINIMAX_API_KEY`；anthropic → `ANTHROPIC_API_KEY`；查 `agentsdk provider/<name>` 的 `Metadata.APIKeyEnv` 即可）

| env | 預設 | 用途 |
| --- | --- | --- |
| `<PROVIDER>_API_KEY` | — | 對應 provider 的 API key，例如 `MINIMAX_API_KEY` |
| `SUPERSET_SUMMARIZER_MODEL` | `MiniMax-M3` | provider catalog 內的 model id |
| `SUPERSET_SUMMARIZER` / `APP_SESSIOND_SUMMARIZER_PROVIDER` | `auto` | 覆寫 provider：`auto` / `heuristic` / registry name |

## 狀態 (Status)

- ✅ Claude hook + Codex hook ingest → JSONL(冪等,只摘要新增 turn)
- ✅ LLM 摘要後端（`pkg/summarize/llm.go`，provider-agnostic via `agentsdk` registry）; provider 對應的 API key 設了即生效，否則 heuristic
- ✅ LLM event FIFO queue；HTTP 429 pause 1 分鐘後重試 queue head
- ⏸ VSCode `superset/src/sessions/`:讀本契約 + TreeView + resume-in-terminal

設計全文見 [`plans/2026-07-31-rate-limit-event-queue.md`](plans/2026-07-31-rate-limit-event-queue.md)。
