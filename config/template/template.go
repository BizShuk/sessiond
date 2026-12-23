// Package template renders hook scripts from config/template/hooks.
package template

import (
	"bytes"
	"embed"
	"fmt"
	"text/template"
)

//go:embed hooks/*
var files embed.FS

// Render executes hooks/<name> as a text template.
func Render(name string, data any) (string, error) {
	raw, err := files.ReadFile("hooks/" + name)
	if err != nil {
		return "", fmt.Errorf("read hook template %s: %w", name, err)
	}
	tpl, err := template.New(name).Parse(string(raw))
	if err != nil {
		return "", fmt.Errorf("parse hook template %s: %w", name, err)
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("render hook template %s: %w", name, err)
	}
	return buf.String(), nil
}
