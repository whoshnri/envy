package guard

import (
	"path/filepath"
	"strings"
)

// CheckCommand returns a non-empty reason when a shell command would read,
// copy, search or write a protected env file other than through envy.
func CheckCommand(cmd string) string {
	for _, seg := range splitCommand(cmd) {
		if r := checkSegment(seg); r != "" {
			return r
		}
	}
	return ""
}

// Commands that may name an env file without reading or printing its
// contents.
var harmless = map[string]bool{
	"ls": true, "stat": true, "test": true, "[": true, "[[": true, "chmod": true,
	"touch": true, "realpath": true, "readlink": true, "dirname": true,
	"basename": true, "echo": true, "printf": true,
}

var harmlessGit = map[string]bool{"check-ignore": true, "status": true, "ls-files": true}

// Prefixes that run the next word as the real command.
var wrappers = map[string]bool{
	"sudo": true, "command": true, "exec": true, "time": true, "nice": true,
	"nohup": true, "env": true,
}

func checkSegment(s segment) string {
	refs := false
	for i, w := range s.words {
		if isExclusion(s.words, i) {
			continue // e.g. --exclude='.env*' keeps env files out; it doesn't read them
		}
		if wordRefersToEnv(w.text) {
			if w.redirect {
				return "this command redirects into or out of a protected env file"
			}
			refs = true
		}
	}

	i := 0
	for i < len(s.words) {
		t := s.words[i].text
		switch {
		case s.words[i].redirect:
		case isAssignment(t):
		case wrappers[t]:
		case i > 0 && wrappers[s.words[i-1].text] && strings.HasPrefix(t, "-"):
		default:
			goto found
		}
		i++
	}
	if refs {
		return "this command touches a protected env file"
	}
	return ""
found:
	name := strings.TrimSuffix(filepath.Base(s.words[i].text), ".exe")
	var args []string
	for _, w := range s.words[i+1:] {
		if !w.redirect {
			args = append(args, w.text)
		}
	}
	if r := searchLeak(name, args); r != "" {
		return r
	}
	switch {
	case !refs:
		return ""
	case s.subst:
		// `ls "$(cat .env)"` prints the contents in an error message.
		return "this command substitutes the output of another command that touches a protected env file"
	case name == "envy":
		return ""
	case harmless[name]:
		return ""
	case name == "git" && len(args) > 0 && harmlessGit[args[0]]:
		return ""
	}
	return "this command touches a protected env file"
}

// searchLeak catches recursive searches that would descend into hidden
// files (and so print matching lines of .env) without excluding env files.
func searchLeak(name string, args []string) string {
	switch name {
	case "grep", "egrep", "fgrep":
		recursive := false
		for i, a := range args {
			switch {
			case a == "--recursive" || a == "--dereference-recursive":
				recursive = true
			case a == "-d" && i+1 < len(args) && args[i+1] == "recurse", a == "--directories=recurse":
				recursive = true
			case len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsAny(a, "rR"):
				recursive = true
			case strings.HasPrefix(a, "--exclude") && strings.Contains(a, ".env"):
				return ""
			}
		}
		if recursive {
			return "recursive grep also reads .env files; add --exclude='.env*' or use rg, which skips hidden files"
		}
	case "rg":
		hidden := false
		for _, a := range args {
			switch {
			case a == "--hidden" || a == "-.":
				hidden = true
			case len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.Count(a, "u") >= 2:
				hidden = true
			case strings.Contains(a, "!.env"):
				return ""
			}
		}
		if hidden {
			return "rg with hidden files enabled also reads .env files; add --glob '!.env*'"
		}
	}
	return ""
}

// isExclusion reports whether words[i] is a search exclusion pattern:
// --exclude=PAT, --exclude PAT, --glob=!PAT, or -g/--glob/--iglob !PAT.
func isExclusion(words []word, i int) bool {
	t := words[i].text
	if strings.HasPrefix(t, "--exclude=") || strings.HasPrefix(t, "--glob=!") || strings.HasPrefix(t, "--iglob=!") {
		return true
	}
	if i == 0 {
		return false
	}
	switch words[i-1].text {
	case "--exclude":
		return true
	case "-g", "--glob", "--iglob":
		return strings.HasPrefix(t, "!")
	}
	return false
}

func isAssignment(w string) bool {
	eq := strings.IndexByte(w, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		c := w[i]
		if !(c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (i > 0 && c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}
