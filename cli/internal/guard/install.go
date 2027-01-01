package guard

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// HookMatcher lists the Claude Code tools the hook inspects.
const HookMatcher = "Bash|Read|Write|Edit|MultiEdit|NotebookEdit|Grep"

var protectedGlobs = []string{
	"**/.env", "**/.env.local", "**/.env.*.local",
	"**/.env.development", "**/.env.production", "**/.env.staging", "**/.env.test",
}

// DenyRules are Claude Code permission rules that stop the built-in file
// tools from opening env files (Read rules also apply to Grep and Glob).
// Permission rules can't express "everything except templates", so they list
// the common names; the hook covers any other .env.* file.
func DenyRules() []string {
	var rules []string
	for _, tool := range []string{"Read", "Edit"} {
		for _, g := range protectedGlobs {
			rules = append(rules, tool+"("+g+")")
		}
	}
	return rules
}

// HookCommand is the command line Claude Code runs for each tool call.
// Windows paths use forward slashes so the shell running the hook doesn't
// treat backslashes as escapes.
func HookCommand(exe string) string {
	exe = filepath.ToSlash(exe)
	if strings.ContainsAny(exe, " \t'\"$") {
		exe = `"` + strings.ReplaceAll(exe, `"`, `\"`) + `"`
	}
	return exe + " guard"
}

// Snippet is the settings fragment that Install merges.
func Snippet(exe string) ([]byte, error) {
	s := map[string]any{}
	merge(s, exe)
	return json.MarshalIndent(s, "", "  ")
}

// Install merges the deny rules and hook into a Claude Code settings file,
// creating it if needed. It returns whether anything changed. A backup of
// the previous file is written next to it as <name>.bak.
func Install(settingsPath, exe string) (changed bool, err error) {
	return edit(settingsPath, func(s map[string]any) bool { return merge(s, exe) })
}

// Uninstall removes what Install added.
func Uninstall(settingsPath string) (changed bool, err error) {
	return edit(settingsPath, unmerge)
}

func edit(settingsPath string, fn func(map[string]any) bool) (bool, error) {
	orig, err := os.ReadFile(settingsPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	s := map[string]any{}
	if len(bytes.TrimSpace(orig)) > 0 {
		if err := json.Unmarshal(orig, &s); err != nil {
			return false, fmt.Errorf("%s is not valid JSON, so it was left unchanged: %w", settingsPath, err)
		}
	}
	if !fn(s) {
		return false, nil
	}
	out, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return false, err
	}
	out = append(out, '\n')
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		return false, err
	}
	perm := fs.FileMode(0o644)
	if orig != nil {
		if fi, err := os.Stat(settingsPath); err == nil {
			perm = fi.Mode().Perm()
		}
		if err := os.WriteFile(settingsPath+".bak", orig, perm); err != nil {
			return false, err
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(settingsPath), ".settings-*.tmp")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		return false, err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	return true, os.Rename(tmp.Name(), settingsPath)
}

func merge(s map[string]any, exe string) bool {
	changed := false
	perms := child(s, "permissions")
	deny, _ := perms["deny"].([]any)
	have := map[string]bool{}
	for _, r := range deny {
		if str, ok := r.(string); ok {
			have[str] = true
		}
	}
	for _, r := range DenyRules() {
		if !have[r] {
			deny = append(deny, r)
			changed = true
		}
	}
	perms["deny"] = deny

	hooks := child(s, "hooks")
	pre, _ := hooks["PreToolUse"].([]any)
	want := HookCommand(exe)
	found := false
	for _, entry := range pre {
		for _, h := range hookList(entry) {
			if cmd, _ := h["command"].(string); isGuardCommand(cmd) {
				found = true
				if cmd != want { // binary moved or reinstalled elsewhere
					h["command"] = want
					changed = true
				}
			}
		}
	}
	if !found {
		pre = append(pre, map[string]any{
			"matcher": HookMatcher,
			"hooks":   []any{map[string]any{"type": "command", "command": want}},
		})
		changed = true
	}
	hooks["PreToolUse"] = pre
	return changed
}

func unmerge(s map[string]any) bool {
	changed := false
	if perms, ok := s["permissions"].(map[string]any); ok {
		if deny, ok := perms["deny"].([]any); ok {
			ours := map[string]bool{}
			for _, r := range DenyRules() {
				ours[r] = true
			}
			kept := deny[:0]
			for _, r := range deny {
				if str, _ := r.(string); ours[str] {
					changed = true
					continue
				}
				kept = append(kept, r)
			}
			perms["deny"] = kept
		}
	}
	if hooks, ok := s["hooks"].(map[string]any); ok {
		if pre, ok := hooks["PreToolUse"].([]any); ok {
			kept := pre[:0]
			for _, entry := range pre {
				hs := hookList(entry)
				var rest []any
				for _, h := range hs {
					if cmd, _ := h["command"].(string); isGuardCommand(cmd) {
						changed = true
						continue
					}
					rest = append(rest, h)
				}
				if len(hs) > 0 && len(rest) == 0 {
					continue // the entry only held our hook
				}
				if m, ok := entry.(map[string]any); ok && len(rest) != len(hs) {
					m["hooks"] = rest
				}
				kept = append(kept, entry)
			}
			hooks["PreToolUse"] = kept
		}
	}
	return changed
}

func isGuardCommand(cmd string) bool {
	return strings.HasSuffix(cmd, " guard") && strings.Contains(filepath.Base(strings.Trim(strings.TrimSuffix(cmd, " guard"), `"`)), "envy")
}

func child(m map[string]any, key string) map[string]any {
	c, ok := m[key].(map[string]any)
	if !ok {
		c = map[string]any{}
		m[key] = c
	}
	return c
}

func hookList(entry any) []map[string]any {
	m, ok := entry.(map[string]any)
	if !ok {
		return nil
	}
	list, _ := m["hooks"].([]any)
	var out []map[string]any
	for _, h := range list {
		if hm, ok := h.(map[string]any); ok {
			out = append(out, hm)
		}
	}
	return out
}
