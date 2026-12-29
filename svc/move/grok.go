package move

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
)

func encodeGrokProject(path string) string {
	return url.PathEscape(path)
}

func planGrok(home, sessionID, newPath string) (*Plan, error) {
	sessionsRoot := filepath.Join(home, ".grok", "sessions")
	entries, err := os.ReadDir(sessionsRoot)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", sessionsRoot, err)
	}

	var matchedProject string
	var matchedSession string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		candidate := filepath.Join(sessionsRoot, entry.Name(), sessionID)
		if fi, err := os.Stat(candidate); err == nil && fi.IsDir() {
			if matchedSession != "" {
				return nil, fmt.Errorf("grok session %q found in multiple projects: %s and %s", sessionID, matchedProject, entry.Name())
			}
			matchedProject = entry.Name()
			matchedSession = candidate
		}
	}
	if matchedSession == "" {
		return nil, nil
	}

	mod, err := latestMod(matchedSession)
	if err != nil {
		return nil, err
	}

	destSession := filepath.Join(sessionsRoot, encodeGrokProject(newPath), sessionID)
	plan := &Plan{
		Agent:      "grok",
		Session:    sessionID,
		NewProject: newPath,
		Moves:      []FileMove{{From: matchedSession, To: destSession}},
		lastMod:    mod,
	}

	if unescaped, err := url.PathUnescape(matchedProject); err == nil {
		plan.OldProject = unescaped
	}

	summarySrc := filepath.Join(matchedSession, "summary.json")
	if _, err := os.Stat(summarySrc); err == nil {
		if cwd := readGrokSummaryCWD(summarySrc); cwd != "" {
			plan.OldProject = cwd
		}
		summaryDst := filepath.Join(destSession, "summary.json")
		plan.grokSummary = summaryDst
		plan.Updates = append(plan.Updates, summaryDst)
	}

	contextSrc := filepath.Join(matchedSession, "prompt_context.json")
	if _, err := os.Stat(contextSrc); err == nil {
		contextDst := filepath.Join(destSession, "prompt_context.json")
		plan.grokContext = contextDst
		plan.Updates = append(plan.Updates, contextDst)
	}

	return plan, nil
}

func readGrokSummaryCWD(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		Info struct {
			CWD string `json:"cwd"`
		} `json:"info"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return ""
	}
	return doc.Info.CWD
}

func applyGrokUpdates(plan *Plan) error {
	if plan.grokSummary != "" {
		if err := updateJSONFile(plan.grokSummary, func(doc map[string]any) bool {
			changed := false
			if info, ok := doc["info"].(map[string]any); ok {
				if cwd, ok := info["cwd"].(string); ok && cwd != "" && filepath.Clean(cwd) != filepath.Clean(plan.NewProject) {
					info["cwd"] = plan.NewProject
					changed = true
				}
			}
			if root, ok := doc["git_root_dir"].(string); ok && root != "" && plan.OldProject != "" && filepath.Clean(root) == filepath.Clean(plan.OldProject) {
				doc["git_root_dir"] = plan.NewProject
				changed = true
			}
			return changed
		}); err != nil {
			return fmt.Errorf("update %s: %w", plan.grokSummary, err)
		}
	}

	if plan.grokContext != "" {
		if err := updateJSONFile(plan.grokContext, func(doc map[string]any) bool {
			wd, ok := doc["working_directory"].(string)
			if !ok || wd == "" || filepath.Clean(wd) == filepath.Clean(plan.NewProject) {
				return false
			}
			doc["working_directory"] = plan.NewProject
			return true
		}); err != nil {
			return fmt.Errorf("update %s: %w", plan.grokContext, err)
		}
	}
	return nil
}

func updateJSONFile(path string, mutate func(map[string]any) bool) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(src, &doc); err != nil {
		return err
	}
	if !mutate(doc) {
		return nil
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	return writeAtomic(path, out, info.Mode().Perm(), info.ModTime())
}
