package hook

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	sessiondcfg "github.com/bizshuk/sessiond/config"
	hooktpl "github.com/bizshuk/sessiond/config/template"
)

const indexKeep = 30 * 24 * time.Hour

var brainSession = regexp.MustCompile(`/brain/([0-9a-f-]{36})/`)

func init() {
	Register(Hook{
		Name:    SessionIndex,
		Run:     runSessionIndex,
		Install: installSessionIndex,
	})
}

// runSessionIndex is the CLI entry. It always returns nil so a Stop hook
// cannot block the host agent.
func runSessionIndex(_ context.Context, args []string) error {
	if err := RunSessionIndex(IndexOptions{Args: args}); err != nil {
		fmt.Fprintf(os.Stderr, "session-index: %v\n", err)
	}
	return nil
}

// IndexOptions is one session-index fire. Args[0], when set, is the host
// (claude, grok, agy, antigravity). Stdin is the agent hook payload.
type IndexOptions struct {
	Args    []string
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	DataDir string
	Home    string
	Now     func() time.Time
	Getenv  func(string) string
	Paused  func() (bool, error)
	Query   func(db, query string) (string, error)
}

type indexInput struct {
	SessionID       string `json:"session_id"`
	Cwd             string `json:"cwd"`
	TranscriptPath  string `json:"transcript_path"`
	TranscriptCamel string `json:"transcriptPath"`
	ConversationID  string `json:"conversationId"`
	Reason          string `json:"reason"`
}

func (in indexInput) transcript() string {
	if in.TranscriptPath != "" {
		return in.TranscriptPath
	}
	return in.TranscriptCamel
}

// RunSessionIndex records one session line in
// ~/.config/sessiond/data/<agent>/<agent>.<YYYY-MM-DD>.md. That tree is the
// index contract (one line per session). It is separate from the superset
// JSONL store.
func RunSessionIndex(opts IndexOptions) error {
	opts = indexDefaults(opts)
	raw, err := io.ReadAll(opts.Stdin)
	if err != nil {
		return err
	}
	var in indexInput
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &in)
	}

	host, err := indexHost(opts.Args, opts.Getenv)
	if err != nil {
		return err
	}
	if host == "agy" || host == "antigravity" {
		fmt.Fprintln(opts.Stdout, "{}")
	}

	paused, pauseErr := opts.Paused()
	if pauseErr != nil {
		fmt.Fprintf(opts.Stderr, "session-index: read pause state: %v\n", pauseErr)
	} else if paused {
		fmt.Fprintf(opts.Stderr, "session-index: paused\n")
		return nil
	}

	switch host {
	case "claude":
		err = indexClaude(&in, opts)
	case "grok":
		err = indexGrok(&in, opts)
	case "agy", "antigravity":
		err = indexAgy(host, &in, opts)
	default:
		fmt.Fprintf(opts.Stderr, "session-index: unknown host %q\n", host)
		return nil
	}
	if err == errIndexSkip {
		return nil
	}
	return err
}

func indexClaude(in *indexInput, opts IndexOptions) error {
	topic, cwd := claudeTopic(in.transcript(), in.Cwd)
	return finishIndex(opts, "claude", in.SessionID, cwd, topic)
}

func indexGrok(in *indexInput, opts IndexOptions) error {
	switch in.Reason {
	case "channel_closed", "shutdown":
		return errIndexSkip
	}
	id := in.SessionID
	if id == "" {
		id = opts.Getenv("GROK_SESSION_ID")
	}
	topic, cwd := grokTopic(opts.Home, id, in.Cwd)
	return finishIndex(opts, "grok", id, cwd, topic)
}

func indexAgy(host string, in *indexInput, opts IndexOptions) error {
	transcript := in.transcript()
	if strings.Contains(transcript, "/.gemini/antigravity/brain/") {
		host = "antigravity"
	}
	id := in.SessionID
	if m := brainSession.FindStringSubmatch(transcript); m != nil {
		id = m[1]
	}
	if id == "" {
		id = in.ConversationID
	}
	topic, cwd, appDir := agyTopic(opts, id, in.Cwd)
	if transcript == "" && appDir == "antigravity" {
		host = "antigravity"
	}
	return finishIndex(opts, host, id, cwd, topic)
}

// errIndexSkip tells RunSessionIndex to exit without writing.
var errIndexSkip = fmt.Errorf("skip")

func finishIndex(opts IndexOptions, host, id, cwd, topic string) error {
	if id == "" {
		return errIndexSkip
	}
	return writeIndex(opts, host, id, cwd, topic)
}

func writeIndex(opts IndexOptions, host, id, cwd, topic string) error {
	cwd = cleanField(cwd)
	topic = cleanField(topic)
	dir := filepath.Join(opts.DataDir, host)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, host+"."+opts.Now().Format("2006-01-02")+".md")
	if prevCwd, prevTopic, ok := previousFields(path, id); ok {
		if cwd == "" && prevCwd != "" && prevCwd != "(unknown)" {
			cwd = prevCwd
		}
		if topic == "" && prevTopic != "" && prevTopic != "(untitled)" {
			topic = prevTopic
		}
	}
	if cwd == "" {
		cwd = "(unknown)"
	}
	if topic == "" {
		topic = "(untitled)"
	}
	line := "- " + id + " | " + cwd + " | " + topic
	if err := upsertLine(path, "- "+id+" | ", line); err != nil {
		return err
	}
	return pruneIndex(opts.DataDir, opts.Now())
}

func indexHost(args []string, getenv func(string) string) (string, error) {
	switch len(args) {
	case 0:
		if getenv("GROK_HOOK_EVENT") != "" {
			return "grok", nil
		}
		return "claude", nil
	case 1:
		return args[0], nil
	default:
		return "", fmt.Errorf("at most one parameter (host); got %d", len(args))
	}
}

func claudeTopic(path, cwd string) (topic, outCwd string) {
	outCwd = cwd
	if path == "" {
		return "", outCwd
	}
	f, err := os.Open(path)
	if err != nil {
		return "", outCwd
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var line struct {
			Type        string `json:"type"`
			Cwd         string `json:"cwd"`
			CustomTitle string `json:"customTitle"`
			AITitle     string `json:"aiTitle"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		if outCwd == "" && line.Cwd != "" {
			outCwd = line.Cwd
		}
		if line.Type == "custom-title" || line.Type == "ai-title" {
			if line.CustomTitle != "" {
				topic = line.CustomTitle
			} else if line.AITitle != "" {
				topic = line.AITitle
			}
		}
	}
	return topic, outCwd
}

func grokTopic(home, id, cwd string) (topic, outCwd string) {
	outCwd = cwd
	if id == "" {
		return "", outCwd
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".grok", "sessions", "*", id, "summary.json"))
	for _, summary := range matches {
		data, err := os.ReadFile(summary)
		if err != nil {
			continue
		}
		var doc struct {
			GeneratedTitle string `json:"generated_title"`
			SessionSummary string `json:"session_summary"`
			Info           struct {
				Cwd string `json:"cwd"`
			} `json:"info"`
		}
		if json.Unmarshal(data, &doc) != nil {
			continue
		}
		switch {
		case doc.GeneratedTitle != "":
			topic = doc.GeneratedTitle
		case doc.SessionSummary != "":
			topic = doc.SessionSummary
		}
		if outCwd == "" && doc.Info.Cwd != "" {
			outCwd = doc.Info.Cwd
		}
	}
	return topic, outCwd
}

func agyTopic(opts IndexOptions, id, cwd string) (topic, outCwd, appDir string) {
	outCwd = cwd
	if id == "" || strings.ContainsAny(id, "'\n\r") {
		return "", outCwd, ""
	}
	db := filepath.Join(opts.Home, ".gemini", "antigravity", "conversation_summaries.db")
	if _, err := os.Stat(db); err != nil {
		return "", outCwd, ""
	}
	topic, _ = opts.Query(db, "select title from conversation_summaries where conversation_id = '"+id+"'")
	if outCwd == "" {
		raw, _ := opts.Query(db, "select workspace_uris from conversation_summaries where conversation_id = '"+id+"'")
		outCwd = firstFileURI(raw)
	}
	appDir, _ = opts.Query(db, "select app_data_dir from conversation_summaries where conversation_id = '"+id+"'")
	return topic, outCwd, strings.TrimSpace(appDir)
}

func firstFileURI(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var uris []string
	if json.Unmarshal([]byte(raw), &uris) != nil {
		return ""
	}
	for _, uri := range uris {
		if !strings.HasPrefix(uri, "file://") {
			continue
		}
		cwd := strings.TrimPrefix(uri, "file://")
		if strings.Contains(cwd, "%") {
			if decoded, err := url.PathUnescape(cwd); err == nil {
				cwd = decoded
			}
		}
		return cwd
	}
	return ""
}

func previousFields(path, id string) (cwd, topic string, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", false
	}
	prefix := "- " + id + " | "
	for _, ln := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(ln, prefix) {
			continue
		}
		rest := ln[len(prefix):]
		if cwd, topic, found := strings.Cut(rest, " | "); found {
			return cwd, topic, true
		}
		return "", rest, true
	}
	return "", "", false
}

func upsertLine(path, prefix, line string) error {
	var lines []string
	if data, err := os.ReadFile(path); err == nil {
		lines = strings.Split(string(data), "\n")
	} else if !os.IsNotExist(err) {
		return err
	}
	found := false
	for i, ln := range lines {
		if strings.HasPrefix(ln, prefix) {
			lines[i] = line
			found = true
		}
	}
	if !found {
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = append(lines[:len(lines)-1], line, "")
		} else if len(lines) == 0 {
			lines = []string{line}
		} else {
			lines = append(lines, line)
		}
	}
	body := strings.Join(lines, "\n")
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return atomicWrite(filepath.Dir(path), path, []byte(body))
}

func atomicWrite(dir, path string, body []byte) error {
	tmp, err := os.CreateTemp(dir, ".session-index.*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_, werr := tmp.Write(body)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmpName)
		if werr != nil {
			return werr
		}
		return cerr
	}
	return os.Rename(tmpName, path)
}

func pruneIndex(dir string, now time.Time) error {
	agents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	cutoff := now.Add(-indexKeep)
	for _, agent := range agents {
		if !agent.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(dir, agent.Name()))
		if err != nil {
			return err
		}
		prefix := agent.Name() + "."
		for _, file := range files {
			name := file.Name()
			if file.IsDir() || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".md") {
				continue
			}
			info, err := file.Info()
			if err != nil || !info.ModTime().Before(cutoff) {
				continue
			}
			_ = os.Remove(filepath.Join(dir, agent.Name(), name))
		}
	}
	return nil
}

func cleanField(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\n", " ", "\r", " ", "|", " ").Replace(s))
}

func indexDefaults(opts IndexOptions) IndexOptions {
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	if opts.Stdout == nil {
		opts.Stdout = io.Discard
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Getenv == nil {
		opts.Getenv = os.Getenv
	}
	if opts.Home == "" {
		opts.Home, _ = os.UserHomeDir()
	}
	if opts.DataDir == "" {
		opts.DataDir = filepath.Join(opts.Home, ".config", "sessiond", "data")
	}
	if opts.Paused == nil {
		opts.Paused = func() (bool, error) { return sessiondcfg.HookPaused(SessionIndex) }
	}
	if opts.Query == nil {
		opts.Query = querySQLite
	}
	return opts
}

func querySQLite(db, query string) (string, error) {
	out, err := exec.Command("sqlite3", "-readonly", db, query).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func installSessionIndex(opts InstallOptions) error {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if strings.Contains(opts.Command, "\n") {
		return fmt.Errorf("command must be a single line")
	}
	bin := opts.Binary
	if bin == "" {
		path, err := os.Executable()
		if err != nil {
			return err
		}
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		bin = path
	}
	if opts.Dir == "" {
		return fmt.Errorf("hook script directory is empty")
	}
	body, err := sessionIndexScript(bin, opts.Command)
	if err != nil {
		return err
	}
	path := filepath.Join(opts.Dir, "session-index.sh")
	fmt.Fprintf(opts.Stdout, "session-index\n  script: %s\n  parameter: host (claude|grok|agy|antigravity), forwarded as \"$@\"\n  example: %s agy\n", path, path)
	existing, readErr := os.ReadFile(path)
	if readErr == nil && string(existing) == body {
		fmt.Fprintln(opts.Stdout, "  status: already installed")
		return nil
	}
	if !opts.Apply {
		fmt.Fprintln(opts.Stdout, "  status: would write (dry-run)")
		return nil
	}
	if err := os.MkdirAll(opts.Dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		return err
	}
	if err := os.Chmod(path, 0o755); err != nil {
		return err
	}
	fmt.Fprintln(opts.Stdout, "  status: written")
	return nil
}

func sessionIndexScript(bin, command string) (string, error) {
	return hooktpl.Render("session-index.sh", map[string]string{
		"Binary":  shellQuote(bin),
		"Command": command,
	})
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
