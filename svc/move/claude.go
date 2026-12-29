package move

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// encodeClaudeProject matches Claude Code's ~/.claude/projects/<encoded> naming:
// keep ASCII letters, digits, and '-'; replace every other rune with '-'.
func encodeClaudeProject(path string) string {
	var b strings.Builder
	b.Grow(len(path))
	for _, r := range path {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

func planClaude(home, sessionID, newPath string) (*Plan, error) {
	projectsRoot := filepath.Join(home, ".claude", "projects")
	entries, err := os.ReadDir(projectsRoot)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", projectsRoot, err)
	}

	var matchedDir string
	jsonlName := sessionID + ".jsonl"
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(projectsRoot, entry.Name())
		_, errJSONL := os.Stat(filepath.Join(dir, jsonlName))
		_, errSubDir := os.Stat(filepath.Join(dir, sessionID))
		if errJSONL == nil || errSubDir == nil {
			if matchedDir != "" {
				return nil, fmt.Errorf("claude session %q found in multiple projects: %s and %s", sessionID, filepath.Base(matchedDir), entry.Name())
			}
			matchedDir = dir
		}
	}
	if matchedDir == "" {
		return nil, nil
	}

	destDir := filepath.Join(projectsRoot, encodeClaudeProject(newPath))
	plan := &Plan{
		Agent:      "claude",
		Session:    sessionID,
		NewProject: newPath,
	}

	srcJSONL := filepath.Join(matchedDir, jsonlName)
	if _, err := os.Stat(srcJSONL); err == nil {
		dstJSONL := filepath.Join(destDir, jsonlName)
		plan.Moves = append(plan.Moves, FileMove{From: srcJSONL, To: dstJSONL})
		plan.claudeFiles = append(plan.claudeFiles, dstJSONL)
		plan.Updates = append(plan.Updates, dstJSONL)
		mod, err := latestMod(srcJSONL)
		if err != nil {
			return nil, err
		}
		if mod.After(plan.lastMod) {
			plan.lastMod = mod
		}
		if cwd, err := readFirstClaudeCWD(srcJSONL); err == nil && cwd != "" {
			plan.OldProject = cwd
		}
	}

	srcSubDir := filepath.Join(matchedDir, sessionID)
	if _, err := os.Stat(srcSubDir); err == nil {
		dstSubDir := filepath.Join(destDir, sessionID)
		plan.Moves = append(plan.Moves, FileMove{From: srcSubDir, To: dstSubDir})
		mod, err := latestMod(srcSubDir)
		if err != nil {
			return nil, err
		}
		if mod.After(plan.lastMod) {
			plan.lastMod = mod
		}
		// Track subagent JSONL files for cwd update.
		subagentsDir := filepath.Join(srcSubDir, "subagents")
		_ = filepath.WalkDir(subagentsDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(path) != ".jsonl" {
				return nil
			}
			rel, err := filepath.Rel(srcSubDir, path)
			if err != nil {
				return nil
			}
			dst := filepath.Join(dstSubDir, rel)
			plan.claudeFiles = append(plan.claudeFiles, dst)
			plan.Updates = append(plan.Updates, dst)
			return nil
		})
	}

	histPath := filepath.Join(home, ".claude", "history.jsonl")
	if hasClaudeHistorySession(histPath, sessionID) {
		plan.claudeHist = histPath
		plan.Updates = append(plan.Updates, histPath)
	}

	return plan, nil
}

func readFirstClaudeCWD(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 10*1024*1024)
	for sc.Scan() {
		var rec struct {
			CWD string `json:"cwd"`
		}
		if err := json.Unmarshal(sc.Bytes(), &rec); err == nil && rec.CWD != "" {
			return rec.CWD, nil
		}
	}
	return "", sc.Err()
}

func hasClaudeHistorySession(histPath, sessionID string) bool {
	f, err := os.Open(histPath)
	if err != nil {
		return false
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 10*1024*1024)
	for sc.Scan() {
		if !bytes.Contains(sc.Bytes(), []byte(sessionID)) {
			continue
		}
		var rec struct {
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal(sc.Bytes(), &rec); err == nil && rec.SessionID == sessionID {
			return true
		}
	}
	return false
}

func applyClaudeUpdates(plan *Plan) error {
	for _, path := range plan.claudeFiles {
		if err := updateJSONLField(path, func(rec map[string]any) bool {
			cwd, ok := rec["cwd"].(string)
			if !ok || cwd == "" {
				return false
			}
			if plan.OldProject != "" && filepath.Clean(cwd) != filepath.Clean(plan.OldProject) {
				return false
			}
			rec["cwd"] = plan.NewProject
			return true
		}); err != nil {
			return fmt.Errorf("update cwd in %s: %w", path, err)
		}
	}

	if plan.claudeHist != "" {
		if err := updateJSONLField(plan.claudeHist, func(rec map[string]any) bool {
			sid, ok := rec["sessionId"].(string)
			if !ok || sid != plan.Session {
				return false
			}
			proj, ok := rec["project"].(string)
			if !ok || filepath.Clean(proj) == filepath.Clean(plan.NewProject) {
				return false
			}
			rec["project"] = plan.NewProject
			return true
		}); err != nil {
			return fmt.Errorf("update project in %s: %w", plan.claudeHist, err)
		}
	}
	return nil
}

func updateJSONLField(path string, mutate func(map[string]any) bool) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	lines := bytes.Split(src, []byte("\n"))
	changed := false
	for i, line := range lines {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal(trimmed, &rec); err != nil {
			continue
		}
		if !mutate(rec) {
			continue
		}
		encoded, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		lines[i] = encoded
		changed = true
	}
	if !changed {
		return nil
	}
	return writeAtomic(path, bytes.Join(lines, []byte("\n")), info.Mode().Perm(), info.ModTime())
}
