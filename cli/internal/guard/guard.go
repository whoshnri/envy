// Package guard decides whether an agent tool call would expose an env file.
// It is driven by Claude Code's PreToolUse hook (see `envy guard`).
//
// It is a strong tripwire, not a sandbox: it catches the ways agents actually
// read files (file tools, cat/grep/sed/cp, redirects, sourcing, nested shells,
// globs like `.e*`, recursive greps) but cannot see inside a script the agent
// wrote earlier and then runs. Pair it with the deny rules from `envy guard
// install`.
package guard

import (
	"encoding/json"
	"path"
	"path/filepath"
	"strings"
)

// Input is the subset of the PreToolUse hook payload that guard needs.
type Input struct {
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
	Cwd       string          `json:"cwd"`
}

type toolArgs struct {
	Command      string `json:"command"`
	FilePath     string `json:"file_path"`
	NotebookPath string `json:"notebook_path"`
	Path         string `json:"path"`
	Glob         string `json:"glob"`
}

// Decide returns a non-empty reason when the call must be blocked.
func Decide(in Input) string {
	var a toolArgs
	if len(in.ToolInput) > 0 {
		_ = json.Unmarshal(in.ToolInput, &a)
	}
	switch in.ToolName {
	case "Bash":
		return CheckCommand(a.Command)
	case "Read", "Write", "Edit", "MultiEdit":
		if protectedPath(a.FilePath, in.Cwd) {
			return "this tool would open a protected env file (" + filepath.Base(a.FilePath) + ")"
		}
	case "NotebookEdit":
		if protectedPath(a.NotebookPath, in.Cwd) {
			return "this tool would open a protected env file"
		}
	case "Grep":
		if protectedPath(a.Path, in.Cwd) || globRefersToEnv(a.Glob) {
			return "this search would read a protected env file"
		}
	}
	return ""
}

// IsEnvName reports whether a file's base name marks it as a protected env
// file. Templates (.env.example, .env.sample, .env.template, .env.dist) are
// not protected.
func IsEnvName(base string) bool {
	switch {
	case strings.HasPrefix(base, "..env"): // envy's own temp files
		return true
	case base == ".env":
		return true
	case !strings.HasPrefix(base, ".env."):
		return false
	}
	switch base {
	case ".env.example", ".env.sample", ".env.template", ".env.dist":
		return false
	}
	return true
}

func protectedPath(p, cwd string) bool {
	if p == "" {
		return false
	}
	if IsEnvName(filepath.Base(p)) {
		return true
	}
	if !filepath.IsAbs(p) && cwd != "" {
		p = filepath.Join(cwd, p)
	}
	if real, err := filepath.EvalSymlinks(p); err == nil && IsEnvName(filepath.Base(real)) {
		return true // a symlink with an innocent name pointing at .env
	}
	return false
}

// globRefersToEnv reports whether a glob pattern could expand to an env
// file. Shells don't match dotfiles with a leading wildcard, so only
// patterns whose base name starts with '.' can reach them.
func globRefersToEnv(p string) bool {
	base := path.Base(filepath.ToSlash(p))
	if !strings.HasPrefix(base, ".") || !strings.ContainsAny(base, "*?[") {
		return false
	}
	for _, name := range []string{".env", ".env.local", ".env.production"} {
		if ok, _ := path.Match(base, name); ok {
			return true
		}
	}
	return false
}

// wordRefersToEnv looks for env file names anywhere inside a shell word, so
// that nested code such as `bash -c "cat .env"` or
// `python -c "open('.env')"` is caught too.
func wordRefersToEnv(w string) bool {
	for _, piece := range strings.FieldsFunc(w, func(r rune) bool { return !isPathRune(r) }) {
		base := piece
		if i := strings.LastIndexByte(piece, '/'); i >= 0 {
			base = piece[i+1:]
		}
		if IsEnvName(base) || globRefersToEnv(base) {
			return true
		}
	}
	return false
}

func isPathRune(r rune) bool {
	return r == '_' || r == '.' || r == '-' || r == '/' || r == '~' ||
		r == '*' || r == '?' || r == '[' || r == ']' ||
		(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}
