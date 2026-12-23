#!/bin/sh
# session-index hook.
# Parameter: host (claude|grok|agy|antigravity), passed through as "$@".
{{if .Command}}{{.Command}}{{else}}exec {{.Binary}} hook session-index "$@"{{end}}
