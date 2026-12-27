package summarize

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxTitleChars = 80
	maxTextChars  = 1600
)

var (
	reUserQuery    = regexp.MustCompile(`(?is)<user_query>([\s\S]*?)</user_query>`)
	reUserRequest  = regexp.MustCompile(`(?is)<USER_REQUEST>([\s\S]*?)</USER_REQUEST>`)
	rePasted       = regexp.MustCompile(`(?is)<pasted_content[^>]*>([\s\S]*?)</pasted_content>`)
	reMetaTag      = regexp.MustCompile(`(?is)<ADDITIONAL_METADATA>[\s\S]*?</ADDITIONAL_METADATA>`)
	reAnyTag       = regexp.MustCompile(`<[^>]+>`)
	reBoxRule      = regexp.MustCompile(`[─━═]+`)
	reLeadingQuote = regexp.MustCompile(`(?m)^\s*>\s*`)
	reWhitespace   = regexp.MustCompile(`\s+`)
)

// DetectAgent returns the agent identifier matching filePath under homeDir.
func DetectAgent(filePath, homeDir string) string {
	norm := filepath.Clean(absPath(filePath))
	roots := []struct {
		rel   string
		agent string
	}{
		{filepath.Join(".claude", "projects"), AgentClaude},
		{filepath.Join(".grok", "sessions"), AgentGrok},
		{filepath.Join(".gemini", "antigravity-cli"), AgentAntigravity},
		{filepath.Join(".gemini", "antigravity"), AgentAntigravity},
		{filepath.Join(".codex", "sessions"), AgentCodex},
	}
	for _, r := range roots {
		prefix := filepath.Clean(filepath.Join(homeDir, r.rel)) + string(filepath.Separator)
		if strings.HasPrefix(norm, prefix) {
			return r.agent
		}
	}
	return ""
}

// ReadSession parses a single session identified by a file path or a single
// session folder under homeDir.
func ReadSession(target, homeDir string) (*Record, error) {
	abs, err := resolveSessionPath(absPath(target), homeDir)
	if err != nil {
		return nil, err
	}
	agent := DetectAgent(abs, homeDir)
	switch agent {
	case AgentClaude:
		return parseClaude(abs)
	case AgentGrok:
		return parseGrok(abs)
	case AgentAntigravity:
		return parseAgy(abs, homeDir)
	case AgentCodex:
		return parseCodex(abs)
	default:
		return nil, fmt.Errorf("unsupported session path: %s", target)
	}
}

// resolveSessionPath maps a single session folder to its primary record file.
func resolveSessionPath(abs, homeDir string) (string, error) {
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return abs, nil
	}

	candidates := []string{
		filepath.Join(abs, "chat_history.jsonl"),
		filepath.Join(abs, "summary.json"),
		filepath.Join(abs, ".system_generated", "logs", "transcript.jsonl"),
		filepath.Join(abs, "transcript.jsonl"),
	}
	if DetectAgent(abs, homeDir) == AgentClaude {
		candidates = append(candidates, filepath.Clean(abs)+".jsonl")
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("no session record found in folder: %s", abs)
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

func parseClaude(filePath string) (*Record, error) {
	st, err := os.Stat(filePath)
	if err != nil {
		return nil, err
	}
	fallbackID := strings.TrimSuffix(filepath.Base(filePath), ".jsonl")
	sessionID := fallbackID
	workspacePath := ""
	customTitle := ""
	firstUserText := ""
	var firstMs, lastMs int64
	malformed := 0

	type pendingTurn struct {
		user           string
		at             string
		assistantTexts []string
		tools          []ToolCall
	}
	var turns []Turn
	var cur *pendingTurn
	flush := func() {
		if cur == nil {
			return
		}
		turns = append(turns, Turn{
			Index:   len(turns) + 1,
			Event:   "Claude",
			User:    clipText(cur.user, maxTextChars),
			Summary: clipText(strings.Join(cur.assistantTexts, "\n\n"), maxTextChars),
			Source:  "native",
			Status:  "ok",
			At:      cur.at,
			Tools:   cur.tools,
		})
		cur = nil
	}

	err = eachLine(filePath, func(line string) {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			malformed++
			return
		}
		if s := strField(obj, "sessionId"); s != "" {
			sessionID = s
		}
		if workspacePath == "" {
			if s := strField(obj, "cwd"); s != "" {
				workspacePath = s
			}
		}
		if tsMs, ok := parseIsoMs(obj["timestamp"]); ok {
			if firstMs == 0 || tsMs < firstMs {
				firstMs = tsMs
			}
			if tsMs > lastMs {
				lastMs = tsMs
			}
		}

		typ := strField(obj, "type")
		switch typ {
		case "custom-title":
			if s := strField(obj, "customTitle"); s != "" {
				customTitle = s
			}
		case "summary":
			if customTitle == "" {
				if s := strField(obj, "summary"); s != "" {
					customTitle = s
				}
			}
		case "user":
			if boolField(obj, "isMeta") || boolField(obj, "isSidechain") {
				return
			}
			msg, _ := obj["message"].(map[string]any)
			content := msg["content"]
			if isToolResultOnly(content) {
				return
			}
			userText := extractTextFromBlocks(content)
			if userText == "" {
				return
			}
			if firstUserText == "" {
				firstUserText = userText
			}
			flush()
			at := strField(obj, "timestamp")
			if at == "" {
				at = st.ModTime().UTC().Format(time.RFC3339)
			}
			cur = &pendingTurn{user: userText, at: at}
		case "assistant":
			if cur == nil || boolField(obj, "isSidechain") {
				return
			}
			msg, _ := obj["message"].(map[string]any)
			blocks, _ := msg["content"].([]any)
			for _, raw := range blocks {
				b, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				switch strField(b, "type") {
				case "text":
					if t := strings.TrimSpace(strField(b, "text")); t != "" {
						cur.assistantTexts = append(cur.assistantTexts, t)
					}
				case "tool_use":
					if name := strField(b, "name"); name != "" {
						var input string
						if b["input"] != nil {
							if bs, err := json.Marshal(b["input"]); err == nil {
								input = string(bs)
							}
						}
						cur.tools = append(cur.tools, ToolCall{
							Name:   name,
							Input:  input,
							Status: "ok",
						})
					}
				}
			}
		}
	})
	if err != nil {
		return nil, err
	}
	flush()

	lastActiveMs := lastMs
	if lastActiveMs == 0 {
		lastActiveMs = st.ModTime().UnixMilli()
	}
	createdMs := firstMs
	if createdMs == 0 {
		createdMs = lastActiveMs
	}
	titleSrc := customTitle
	if titleSrc == "" {
		titleSrc = firstUserText
	}
	return &Record{
		Meta: Meta{
			Agent:         AgentClaude,
			SessionID:     sessionID,
			WorkspacePath: workspacePath,
			Title:         cleanTitle(titleSrc, fallbackID),
			Resume: &Resume{
				Kind:    "terminal",
				Command: "claude --resume " + sessionID,
				Cwd:     workspacePath,
			},
			CreatedAt: time.UnixMilli(createdMs).UTC().Format(time.RFC3339),
		},
		Turns:          turns,
		FilePath:       filePath,
		SizeBytes:      st.Size(),
		LastActiveMs:   lastActiveMs,
		MalformedLines: malformed,
	}, nil
}

type grokSummaryJSON struct {
	Info struct {
		ID  string `json:"id"`
		Cwd string `json:"cwd"`
	} `json:"info"`
	GeneratedTitle  string `json:"generated_title"`
	SessionSummary  string `json:"session_summary"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
	LastActiveAt    string `json:"last_active_at"`
	NumChatMessages int    `json:"num_chat_messages"`
	NumMessages     int    `json:"num_messages"`
}

func parseGrok(filePath string) (*Record, error) {
	sessionDir := filepath.Dir(filePath)
	summaryPath := filepath.Join(sessionDir, "summary.json")
	chatPath := filepath.Join(sessionDir, "chat_history.jsonl")

	chatStat, chatErr := os.Stat(chatPath)
	sumStat, sumErr := os.Stat(summaryPath)
	if chatErr != nil && sumErr != nil {
		return nil, chatErr
	}

	backingPath := chatPath
	sizeBytes := int64(0)
	fallbackMtime := time.Now().UnixMilli()
	if chatErr == nil {
		sizeBytes = chatStat.Size()
		fallbackMtime = chatStat.ModTime().UnixMilli()
	} else {
		backingPath = summaryPath
		sizeBytes = sumStat.Size()
		fallbackMtime = sumStat.ModTime().UnixMilli()
	}
	if sumErr == nil {
		fallbackMtime = sumStat.ModTime().UnixMilli()
	}

	var raw grokSummaryJSON
	if data, err := os.ReadFile(summaryPath); err == nil {
		_ = json.Unmarshal(data, &raw)
	}

	id := raw.Info.ID
	if id == "" {
		id = filepath.Base(sessionDir)
	}
	lastActiveMs := fallbackMtime
	for _, ts := range []string{raw.LastActiveAt, raw.UpdatedAt, raw.CreatedAt} {
		if ms, ok := parseIsoMs(ts); ok {
			lastActiveMs = ms
			break
		}
	}
	createdAt := raw.CreatedAt
	if createdAt == "" {
		createdAt = time.UnixMilli(lastActiveMs).UTC().Format(time.RFC3339)
	}
	titleSrc := raw.GeneratedTitle
	if titleSrc == "" {
		titleSrc = raw.SessionSummary
	}

	type pendingTurn struct {
		user           string
		assistantTexts []string
		tools          []ToolCall
	}
	var turns []Turn
	malformed := 0

	if chatErr == nil {
		var cur *pendingTurn
		flush := func() {
			if cur == nil {
				return
			}
			turns = append(turns, Turn{
				Index:   len(turns) + 1,
				Event:   "Grok",
				User:    clipText(cur.user, maxTextChars),
				Summary: clipText(strings.Join(cur.assistantTexts, "\n\n"), maxTextChars),
				Source:  "native",
				Status:  "ok",
				At:      time.UnixMilli(lastActiveMs).UTC().Format(time.RFC3339),
				Tools:   cur.tools,
			})
			cur = nil
		}
		err := eachLine(chatPath, func(line string) {
			var obj map[string]any
			if err := json.Unmarshal([]byte(line), &obj); err != nil {
				malformed++
				return
			}
			switch strField(obj, "type") {
			case "user":
				rawUser := extractTextFromBlocks(obj["content"])
				userText := rawUser
				if m := reUserQuery.FindStringSubmatch(rawUser); len(m) > 1 {
					userText = m[1]
				}
				userText = strings.TrimSpace(userText)
				if userText == "" {
					return
				}
				flush()
				cur = &pendingTurn{user: userText}
			case "assistant":
				if cur == nil {
					return
				}
				if t := extractTextFromBlocks(obj["content"]); t != "" {
					cur.assistantTexts = append(cur.assistantTexts, t)
				}
				tcs, _ := obj["tool_calls"].([]any)
				for _, item := range tcs {
					tc, ok := item.(map[string]any)
					if !ok {
						continue
					}
					fn, _ := tc["function"].(map[string]any)
					name := strField(tc, "name")
					if name == "" {
						name = strField(fn, "name")
					}
					if name != "" {
						cur.tools = append(cur.tools, ToolCall{
							Name:   name,
							Input:  strField(fn, "arguments"),
							Status: "ok",
						})
					}
				}
			}
		})
		if err != nil {
			return nil, err
		}
		flush()
	}

	return &Record{
		Meta: Meta{
			Agent:         AgentGrok,
			SessionID:     id,
			WorkspacePath: raw.Info.Cwd,
			Title:         cleanTitle(titleSrc, id),
			Resume: &Resume{
				Kind:    "terminal",
				Command: "grok --resume " + id,
				Cwd:     raw.Info.Cwd,
			},
			CreatedAt: createdAt,
		},
		Turns:          turns,
		FilePath:       backingPath,
		SizeBytes:      sizeBytes,
		LastActiveMs:   lastActiveMs,
		MalformedLines: malformed,
	}, nil
}

type agyConvIndex struct {
	id        string
	workspace string
	prompts   []string
	firstMs   int64
	lastMs    int64
}

func readAgyHistoryIndex(agyRoot string) map[string]*agyConvIndex {
	out := make(map[string]*agyConvIndex)
	histPath := filepath.Join(agyRoot, "history.jsonl")
	_ = eachLine(histPath, func(line string) {
		var obj struct {
			Display        string `json:"display"`
			Timestamp      int64  `json:"timestamp"`
			Workspace      string `json:"workspace"`
			ConversationID string `json:"conversationId"`
		}
		if err := json.Unmarshal([]byte(line), &obj); err != nil || obj.ConversationID == "" {
			return
		}
		prompt := strings.TrimSpace(obj.Display)
		ex, ok := out[obj.ConversationID]
		if !ok {
			var prompts []string
			if prompt != "" {
				prompts = []string{prompt}
			}
			out[obj.ConversationID] = &agyConvIndex{
				id:        obj.ConversationID,
				workspace: obj.Workspace,
				prompts:   prompts,
				firstMs:   obj.Timestamp,
				lastMs:    obj.Timestamp,
			}
			return
		}
		if prompt != "" {
			ex.prompts = append(ex.prompts, prompt)
		}
		if obj.Timestamp > 0 && (ex.firstMs == 0 || obj.Timestamp < ex.firstMs) {
			ex.firstMs = obj.Timestamp
		}
		if obj.Timestamp > ex.lastMs {
			ex.lastMs = obj.Timestamp
		}
	})
	return out
}

func pickAgyTitle(prompts []string, fallback string) string {
	for _, p := range prompts {
		if !strings.HasPrefix(p, "/") {
			return cleanTitle(p, fallback)
		}
	}
	if len(prompts) > 0 {
		return cleanTitle(prompts[0], fallback)
	}
	return fallback
}

func parseAgy(filePath, homeDir string) (*Record, error) {
	agyRoot := filepath.Join(homeDir, ".gemini", "antigravity-cli")
	if strings.HasPrefix(filePath, filepath.Clean(filepath.Join(homeDir, ".gemini", "antigravity"))+string(filepath.Separator)) {
		agyRoot = filepath.Join(homeDir, ".gemini", "antigravity")
	}
	isTranscript := strings.HasSuffix(filePath, "transcript.jsonl")
	convID := strings.TrimSuffix(filepath.Base(filePath), ".db")
	if isTranscript {
		// .../<convId>/.system_generated/logs/transcript.jsonl
		convID = filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(filePath))))
	}
	index := readAgyHistoryIndex(agyRoot)
	conv := index[convID]

	var turns []Turn
	malformed := 0
	var firstMs, lastMs int64
	if conv != nil {
		firstMs = conv.firstMs
		lastMs = conv.lastMs
	}

	if isTranscript {
		type pendingTurn struct {
			user           string
			at             string
			assistantTexts []string
			tools          []ToolCall
		}
		var cur *pendingTurn
		flush := func() {
			if cur == nil {
				return
			}
			turns = append(turns, Turn{
				Index:   len(turns) + 1,
				Event:   "Antigravity",
				User:    clipText(cur.user, maxTextChars),
				Summary: clipText(strings.Join(cur.assistantTexts, "\n\n"), maxTextChars),
				Source:  "native",
				Status:  "ok",
				At:      cur.at,
				Tools:   cur.tools,
			})
			cur = nil
		}
		err := eachLine(filePath, func(line string) {
			var obj map[string]any
			if err := json.Unmarshal([]byte(line), &obj); err != nil {
				malformed++
				return
			}
			if tsMs, ok := parseIsoMs(obj["created_at"]); ok {
				if firstMs == 0 || tsMs < firstMs {
					firstMs = tsMs
				}
				if tsMs > lastMs {
					lastMs = tsMs
				}
			}
			switch strField(obj, "type") {
			case "USER_INPUT":
				content := strField(obj, "content")
				if content == "" {
					return
				}
				flush()
				userText := content
				if m := reUserRequest.FindStringSubmatch(content); len(m) > 1 {
					userText = m[1]
				}
				at := strField(obj, "created_at")
				if at == "" {
					ms := lastMs
					if ms == 0 {
						ms = time.Now().UnixMilli()
					}
					at = time.UnixMilli(ms).UTC().Format(time.RFC3339)
				}
				cur = &pendingTurn{user: strings.TrimSpace(userText), at: at}
			case "PLANNER_RESPONSE":
				if cur == nil {
					return
				}
				if t := strings.TrimSpace(strField(obj, "content")); t != "" {
					cur.assistantTexts = append(cur.assistantTexts, t)
				}
				tcs, _ := obj["tool_calls"].([]any)
				for _, item := range tcs {
					tc, ok := item.(map[string]any)
					if !ok {
						continue
					}
					if name := strField(tc, "name"); name != "" {
						var input string
						if tc["args"] != nil {
							if bs, err := json.Marshal(tc["args"]); err == nil {
								input = string(bs)
							}
						}
						cur.tools = append(cur.tools, ToolCall{
							Name:   name,
							Input:  input,
							Status: "ok",
						})
					}
				}
			}
		})
		if err != nil {
			return nil, err
		}
		flush()
	} else if conv != nil {
		ms := conv.lastMs
		if ms == 0 {
			ms = time.Now().UnixMilli()
		}
		at := time.UnixMilli(ms).UTC().Format(time.RFC3339)
		for i, p := range conv.prompts {
			turns = append(turns, Turn{
				Index:  i + 1,
				Event:  "Antigravity",
				User:   clipText(p, maxTextChars),
				Source: "native",
				Status: "ok",
				At:     at,
			})
		}
	} else {
		return nil, fmt.Errorf("antigravity session not found in history: %s", convID)
	}

	st, _ := os.Stat(filePath)
	sizeBytes := int64(0)
	if st != nil {
		sizeBytes = st.Size()
	}
	lastActiveMs := lastMs
	if lastActiveMs == 0 && st != nil {
		lastActiveMs = st.ModTime().UnixMilli()
	}
	if lastActiveMs == 0 {
		lastActiveMs = time.Now().UnixMilli()
	}
	createdMs := firstMs
	if createdMs == 0 {
		createdMs = lastActiveMs
	}
	workspacePath := ""
	title := ""
	if conv != nil {
		workspacePath = conv.workspace
		title = pickAgyTitle(conv.prompts, convID)
	} else if len(turns) > 0 {
		title = cleanTitle(turns[0].User, convID)
	} else {
		title = convID
	}

	return &Record{
		Meta: Meta{
			Agent:         AgentAntigravity,
			SessionID:     convID,
			WorkspacePath: workspacePath,
			Title:         title,
			Resume: &Resume{
				Kind:    "terminal",
				Command: "agy --resume " + convID,
				Cwd:     workspacePath,
			},
			CreatedAt: time.UnixMilli(createdMs).UTC().Format(time.RFC3339),
		},
		Turns:          turns,
		FilePath:       filePath,
		SizeBytes:      sizeBytes,
		LastActiveMs:   lastActiveMs,
		MalformedLines: malformed,
	}, nil
}

func parseCodex(filePath string) (*Record, error) {
	st, err := os.Stat(filePath)
	if err != nil {
		return nil, err
	}
	fallbackID := strings.TrimSuffix(filepath.Base(filePath), ".jsonl")
	sessionID := fallbackID
	workspacePath := ""
	var firstMs, lastMs int64
	malformed := 0

	type pendingTurn struct {
		user           string
		at             string
		assistantTexts []string
	}
	var turns []Turn
	var cur *pendingTurn
	flush := func() {
		if cur == nil {
			return
		}
		turns = append(turns, Turn{
			Index:   len(turns) + 1,
			Event:   "Codex",
			User:    clipText(cur.user, maxTextChars),
			Summary: clipText(strings.Join(cur.assistantTexts, "\n\n"), maxTextChars),
			Source:  "native",
			Status:  "ok",
			At:      cur.at,
		})
		cur = nil
	}

	err = eachLine(filePath, func(line string) {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			malformed++
			return
		}
		if tsMs, ok := parseIsoMs(obj["timestamp"]); ok {
			if firstMs == 0 || tsMs < firstMs {
				firstMs = tsMs
			}
			if tsMs > lastMs {
				lastMs = tsMs
			}
		}
		payload, _ := obj["payload"].(map[string]any)
		switch strField(obj, "type") {
		case "session_meta":
			if payload != nil {
				if id := strField(payload, "id"); id != "" {
					sessionID = id
				}
				if cwd := strField(payload, "cwd"); cwd != "" {
					workspacePath = cwd
				}
			}
		case "response_item":
			if payload == nil || strField(payload, "type") != "message" {
				return
			}
			msgText := extractTextFromBlocks(payload["content"])
			if msgText == "" {
				return
			}
			switch strField(payload, "role") {
			case "user":
				flush()
				at := strField(obj, "timestamp")
				if at == "" {
					at = st.ModTime().UTC().Format(time.RFC3339)
				}
				cur = &pendingTurn{user: msgText, at: at}
			case "assistant":
				if cur != nil {
					cur.assistantTexts = append(cur.assistantTexts, msgText)
				}
			}
		}
	})
	if err != nil {
		return nil, err
	}
	flush()

	lastActiveMs := lastMs
	if lastActiveMs == 0 {
		lastActiveMs = st.ModTime().UnixMilli()
	}
	createdMs := firstMs
	if createdMs == 0 {
		createdMs = lastActiveMs
	}
	firstUser := ""
	if len(turns) > 0 {
		firstUser = turns[0].User
	}

	return &Record{
		Meta: Meta{
			Agent:         AgentCodex,
			SessionID:     sessionID,
			WorkspacePath: workspacePath,
			Title:         cleanTitle(firstUser, fallbackID),
			Resume: &Resume{
				Kind:    "terminal",
				Command: "codex resume " + sessionID,
				Cwd:     workspacePath,
			},
			CreatedAt: time.UnixMilli(createdMs).UTC().Format(time.RFC3339),
		},
		Turns:          turns,
		FilePath:       filePath,
		SizeBytes:      st.Size(),
		LastActiveMs:   lastActiveMs,
		MalformedLines: malformed,
	}, nil
}

func eachLine(filePath string, fn func(line string)) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	r := bufio.NewReader(f)
	for {
		line, err := r.ReadString('\n')
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			fn(trimmed)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func strField(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func boolField(m map[string]any, key string) bool {
	b, _ := m[key].(bool)
	return b
}

func parseIsoMs(v any) (int64, bool) {
	s, ok := v.(string)
	if !ok || s == "" {
		return 0, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UnixMilli(), true
		}
	}
	return 0, false
}

func clipText(raw string, maxChars int) string {
	s := strings.TrimSpace(raw)
	if utf8.RuneCountInString(s) <= maxChars {
		return s
	}
	return string([]rune(s)[:maxChars]) + "…"
}

func cleanTitle(raw, fallback string) string {
	if raw == "" {
		return fallback
	}
	text := raw
	if m := reUserQuery.FindStringSubmatch(text); len(m) > 1 {
		text = m[1]
	}
	if m := reUserRequest.FindStringSubmatch(text); len(m) > 1 {
		text = m[1]
	}
	text = rePasted.ReplaceAllString(text, "$1")
	text = reMetaTag.ReplaceAllString(text, "")
	text = reAnyTag.ReplaceAllString(text, " ")
	text = reBoxRule.ReplaceAllString(text, " ")
	text = reLeadingQuote.ReplaceAllString(text, "")
	text = reWhitespace.ReplaceAllString(text, " ")
	text = strings.TrimSpace(text)
	if text == "" {
		return fallback
	}
	return clipText(text, maxTitleChars)
}

func extractTextFromBlocks(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, item := range c {
			switch b := item.(type) {
			case string:
				parts = append(parts, b)
			case map[string]any:
				switch strField(b, "type") {
				case "text", "input_text", "output_text":
					if t := strField(b, "text"); t != "" {
						parts = append(parts, t)
					}
				}
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	default:
		return ""
	}
}

func isToolResultOnly(content any) bool {
	blocks, ok := content.([]any)
	if !ok || len(blocks) == 0 {
		return false
	}
	for _, item := range blocks {
		b, ok := item.(map[string]any)
		if !ok || strField(b, "type") != "tool_result" {
			return false
		}
	}
	return true
}
