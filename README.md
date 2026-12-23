# sessiond

Agent lifecycle hooks. `session-index` 在 Stop 時把當日 session 寫成一行索引.

獨立 Go module(`github.com/bizshuk/sessiond`),import 框架層 `gosdk`(config/data dir)。

## 用法 (Usage)

```bash
sessiond hook session-index [host]           # 當日 session 索引; host 是 hook parameter
sessiond install hook session-index          # dry-run 預覽 session-index.sh
sessiond install hook session-index --apply  # 寫入 config/hooks/session-index.sh
sessiond pause <hook>                        # 暫停一個 hook (session-index)
sessiond resume <hook>                       # 恢復一個 hook
sessiond --version
```

子命令採 cobra 風格 (spf13/cobra). `hook` 失敗只寫 stderr, 回傳 nil, 避免非零 exit 擋住宿主 agent 的 Stop.

`pause <hook>` / `resume <hook>` 透過 gosdk `config --update` 寫入 `~/.config/superset/settings.json` 的 `sessiond.hooks.<hook>.paused`. 每個 hook 自己讀自己的 flag. `pause` 立即生效; paused 期間的事件被忽略, `resume` 不會重播.

具名 hook 的參數是命令列上 hook 名稱後面的 positional arguments, agent JSON 仍走 stdin. `session-index` 的參數是 host (`claude`, `grok`, `agy`, `antigravity`); 省略時有 `GROK_HOOK_EVENT` 記成 `grok`, 否則記成 `claude`. 安裝出的 `session-index.sh` 把 `"$@"` 原樣轉給 `sessiond hook session-index`. 要固定 host 就用 `sessiond install hook session-index --command '<line>' --apply`. 索引寫到 `~/.config/sessiond/data/<agent>/<agent>.<YYYY-MM-DD>.md`, 一行一個 session (`- <session_id> | <cwd> | <topic>`), 超過 30 天的檔案會刪除.

## 開發 (Dev)

```bash
go test ./...
go build -o ~/.local/bin/sessiond .
```
