#!/bin/sh
# redact hook (Claude Code): UserPromptSubmit, PostToolUse.
{{if .Command}}{{.Command}}{{else}}exec {{.Binary}} hook redact{{end}}
