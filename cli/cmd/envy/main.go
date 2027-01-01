// Command envy edits .env files without ever printing their values.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/whoshnri/envy/cli/internal/dotenv"
	"github.com/whoshnri/envy/cli/internal/flock"
	"github.com/whoshnri/envy/cli/internal/guard"
	"github.com/whoshnri/envy/cli/internal/store"
)

var version = "dev" // release builds set this with -ldflags "-X main.version=..."

const (
	exitOK = iota
	exitErr
	exitUsage
	exitNotFound
	exitBusy
	exitEmpty
)

const maxStdinValue = 1 << 20

const usage = `envy - let agents edit .env files without exposing their values

Usage:
  envy set     KEY [VALUE] [flags]   add KEY, or update it if it exists
  envy replace KEY [VALUE] [flags]   update KEY; fails if it does not exist
  envy delete  KEY [flags]           remove KEY; fails if it does not exist
  envy check   KEY [flags]           is KEY present and non-empty? (exit 0, 3 or 5)
  envy copy    KEY --to FILE         copy KEY's value between files without revealing it
  envy keys    [flags]               list key names (never values)
  envy guard install|uninstall|print   set up the Claude Code hook that blocks direct access
  envy version

Flags:
  -f, --file PATH         env file to operate on (default ".env")
      --stdin             read VALUE from stdin instead of an argument
      --timeout DURATION  how long to wait for the file lock (default 5s)
  copy: --from PATH (default ".env"), --to PATH (required), --as NEW_KEY

Use "--" before a VALUE that starts with "-":  envy set PORT -- -1

Exit codes:
  0 ok   1 error   2 usage   3 key not found   4 file busy or changed underneath
  5 key present but empty (check)
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

type cli struct {
	stdin          io.Reader
	stdout, stderr io.Writer
}

func (c *cli) fail(code int, format string, a ...any) int {
	fmt.Fprintf(c.stderr, "envy: "+format+"\n", a...)
	return code
}

func (c *cli) out(format string, a ...any) {
	fmt.Fprintf(c.stdout, format+"\n", a...)
}

// opts holds every flag; each command only registers the ones it accepts.
type opts struct {
	file, from, to, as, settings string
	stdin, project               bool
	timeout                      time.Duration
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	c := &cli{stdin: stdin, stdout: stdout, stderr: stderr}
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}
	cmd, args := args[0], args[1:]

	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return exitOK
	case "version", "--version":
		c.out("%s", versionString())
		return exitOK
	}

	var o opts
	fset := flag.NewFlagSet("envy "+cmd, flag.ContinueOnError)
	fset.SetOutput(io.Discard)
	fileFlags := func() {
		fset.StringVar(&o.file, "f", ".env", "")
		fset.StringVar(&o.file, "file", ".env", "")
	}
	timeoutFlag := func() { fset.DurationVar(&o.timeout, "timeout", 5*time.Second, "") }

	switch cmd {
	case "set", "replace":
		fileFlags()
		timeoutFlag()
		fset.BoolVar(&o.stdin, "stdin", false, "")
	case "delete":
		fileFlags()
		timeoutFlag()
	case "check", "keys":
		fileFlags()
	case "copy":
		timeoutFlag()
		fset.StringVar(&o.from, "from", ".env", "")
		fset.StringVar(&o.to, "to", "", "")
		fset.StringVar(&o.as, "as", "", "")
	case "guard":
		fset.BoolVar(&o.project, "project", false, "")
		fset.StringVar(&o.settings, "settings", "", "")
	default:
		return c.fail(exitUsage, "unknown command %q (see 'envy help')", cmd)
	}

	pos, err := parseInterspersed(fset, args)
	if err != nil {
		return c.fail(exitUsage, "%v", err)
	}

	switch cmd {
	case "set", "replace":
		return c.setOrReplace(cmd, pos, o)
	case "delete":
		return c.delete(pos, o)
	case "check":
		return c.check(pos, o)
	case "copy":
		return c.copy(pos, o)
	case "keys":
		return c.keys(pos, o)
	default:
		return c.guard(pos, o)
	}
}

func (c *cli) setOrReplace(cmd string, pos []string, o opts) int {
	var value []byte
	var err error
	switch {
	case len(pos) == 2 && !o.stdin:
		value = []byte(pos[1])
	case len(pos) == 1 && o.stdin:
		if value, err = readValue(c.stdin); err != nil {
			return c.fail(exitErr, "reading stdin: %v", err)
		}
	case len(pos) == 1:
		return c.fail(exitUsage, "%s needs a VALUE argument or --stdin", cmd)
	default:
		return c.fail(exitUsage, "usage: envy %s KEY [VALUE] [--stdin] [-f FILE]", cmd)
	}
	defer clear(value)

	key, mode := pos[0], dotenv.Upsert
	if cmd == "replace" {
		mode = dotenv.ReplaceOnly
	}
	res, err := store.Apply(o.file, []dotenv.Edit{{Key: key, Value: value, Mode: mode}},
		store.Options{LockTimeout: o.timeout})
	if code := c.applyErr(err, key, o.file, o.timeout, "use 'envy set' to add it"); code != exitOK {
		return code
	}
	c.report(res[0], o.file)
	return exitOK
}

func (c *cli) delete(pos []string, o opts) int {
	if len(pos) != 1 {
		return c.fail(exitUsage, "usage: envy delete KEY [-f FILE]")
	}
	key := pos[0]
	res, err := store.Apply(o.file, []dotenv.Edit{{Key: key, Mode: dotenv.Delete}},
		store.Options{LockTimeout: o.timeout})
	if code := c.applyErr(err, key, o.file, o.timeout, "nothing to delete"); code != exitOK {
		return code
	}
	c.report(res[0], o.file)
	return exitOK
}

func (c *cli) check(pos []string, o opts) int {
	if len(pos) != 1 {
		return c.fail(exitUsage, "usage: envy check KEY [-f FILE]")
	}
	key := pos[0]
	if err := dotenv.ValidateKey(key); err != nil {
		return c.fail(exitUsage, "%v", err)
	}
	raw, found, err := store.Lookup(o.file, key)
	defer clear(raw)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return c.fail(exitNotFound, "%s not found: %s does not exist", key, o.file)
	case err != nil:
		return c.fail(exitErr, "%v", err)
	case !found:
		return c.fail(exitNotFound, "%s not found in %s", key, o.file)
	case dotenv.IsEmpty(raw):
		c.out("%s is present in %s but empty", key, o.file)
		return exitEmpty
	}
	c.out("%s is set in %s", key, o.file)
	return exitOK
}

func (c *cli) copy(pos []string, o opts) int {
	if len(pos) != 1 || o.to == "" {
		return c.fail(exitUsage, "usage: envy copy KEY --to FILE [--from FILE] [--as NEW_KEY]")
	}
	key, dest := pos[0], pos[0]
	if o.as != "" {
		dest = o.as
	}
	for _, k := range []string{key, dest} {
		if err := dotenv.ValidateKey(k); err != nil {
			return c.fail(exitUsage, "%v", err)
		}
	}
	if key == dest && store.SameFile(o.from, o.to) {
		return c.fail(exitUsage, "source and destination are the same key in the same file")
	}
	raw, found, err := store.Lookup(o.from, key)
	defer clear(raw)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return c.fail(exitNotFound, "%s not found: %s does not exist", key, o.from)
	case err != nil:
		return c.fail(exitErr, "%v", err)
	case !found:
		return c.fail(exitNotFound, "%s not found in %s", key, o.from)
	}
	res, err := store.Apply(o.to, []dotenv.Edit{{Key: dest, Value: raw, Mode: dotenv.Upsert, Encoded: true}},
		store.Options{LockTimeout: o.timeout})
	if code := c.applyErr(err, dest, o.to, o.timeout, ""); code != exitOK {
		return code
	}
	verb := "added"
	if res[0].Outcome == dotenv.Updated {
		verb = "updated"
	}
	c.out("copied %s from %s to %s as %s (%s)", key, o.from, o.to, dest, verb)
	return exitOK
}

func (c *cli) keys(pos []string, o opts) int {
	if len(pos) != 0 {
		return c.fail(exitUsage, "keys takes no arguments")
	}
	keys, err := store.Keys(o.file)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return c.fail(exitErr, "%s does not exist", o.file)
		}
		return c.fail(exitErr, "%v", err)
	}
	for _, k := range keys {
		c.out("%s", k)
	}
	return exitOK
}

// guard with no arguments is the Claude Code PreToolUse hook: it reads the
// tool call as JSON on stdin and exits 2 (block, reason on stderr) when the
// call would expose an env file.
func (c *cli) guard(pos []string, o opts) int {
	if len(pos) == 0 {
		var in guard.Input
		if err := json.NewDecoder(io.LimitReader(c.stdin, 4<<20)).Decode(&in); err != nil {
			return c.fail(exitErr, "guard: could not parse hook input: %v", err)
		}
		if reason := guard.Decide(in); reason != "" {
			fmt.Fprintf(c.stderr, "Blocked by envy guard: %s.\n"+
				"Env files (.env, .env.local, ...) must never be read, searched, copied or edited directly. "+
				"Use envy instead: envy keys | check KEY | set KEY VALUE | replace KEY VALUE | delete KEY | copy KEY --to FILE. "+
				"If the user really needs this exact command, ask them to run it themselves.\n", reason)
			return exitUsage // exit code 2 tells Claude Code to block the call
		}
		return exitOK
	}
	if len(pos) != 1 {
		return c.fail(exitUsage, "usage: envy guard [install|uninstall|print] [--project]")
	}

	exe := "envy" // project settings are shared, so rely on PATH there
	if !o.project {
		p, err := os.Executable()
		if err != nil {
			return c.fail(exitErr, "locating envy binary: %v", err)
		}
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		exe = p
	}
	settings := o.settings
	if settings == "" {
		if o.project {
			settings = filepath.Join(".claude", "settings.json")
		} else {
			home, err := os.UserHomeDir()
			if err != nil {
				return c.fail(exitErr, "%v", err)
			}
			settings = filepath.Join(home, ".claude", "settings.json")
		}
	}

	switch pos[0] {
	case "print":
		b, err := guard.Snippet(exe)
		if err != nil {
			return c.fail(exitErr, "%v", err)
		}
		c.out("%s", b)
	case "install":
		changed, err := guard.Install(settings, exe)
		if err != nil {
			return c.fail(exitErr, "%v", err)
		}
		if !changed {
			c.out("envy guard already installed in %s", settings)
		} else {
			c.out("installed envy guard in %s (hook: %s, %d deny rules)", settings, guard.HookCommand(exe), len(guard.DenyRules()))
			c.out("Claude Code reloads settings automatically; running sessions are protected now")
		}
	case "uninstall":
		changed, err := guard.Uninstall(settings)
		if err != nil {
			return c.fail(exitErr, "%v", err)
		}
		if changed {
			c.out("removed envy guard from %s", settings)
		} else {
			c.out("envy guard was not installed in %s", settings)
		}
	default:
		return c.fail(exitUsage, "unknown guard action %q (install, uninstall or print)", pos[0])
	}
	return exitOK
}

// applyErr maps store.Apply errors to exit codes. It returns exitOK for nil.
func (c *cli) applyErr(err error, key, file string, timeout time.Duration, missingHint string) int {
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, dotenv.ErrInvalidKey):
		return c.fail(exitUsage, "%v", err)
	case errors.Is(err, store.ErrMissing):
		if missingHint != "" {
			return c.fail(exitNotFound, "%s not found in %s (%s)", key, file, missingHint)
		}
		return c.fail(exitNotFound, "%s not found in %s", key, file)
	case errors.Is(err, flock.ErrTimeout):
		return c.fail(exitBusy, "%s is locked by another envy process (waited %s)", file, timeout)
	case errors.Is(err, store.ErrConflict):
		return c.fail(exitBusy, "%s: %v", file, err)
	default:
		return c.fail(exitErr, "%v", err)
	}
}

func (c *cli) report(r dotenv.Result, file string) {
	switch r.Outcome {
	case dotenv.Added:
		c.out("added %s to %s", r.Key, file)
	case dotenv.Updated, dotenv.Deleted:
		verb, prep := "updated", "in"
		if r.Outcome == dotenv.Deleted {
			verb, prep = "deleted", "from"
		}
		if r.Occurrences > 1 {
			c.out("%s %s %s %s (%d occurrences)", verb, r.Key, prep, file, r.Occurrences)
		} else {
			c.out("%s %s %s %s", verb, r.Key, prep, file)
		}
	}
}

// versionString prefers the version stamped at build time, then the module
// version recorded by `go install ...@version`.
func versionString() string {
	if version != "dev" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return version
}

// parseInterspersed lets flags appear before, between or after positionals,
// which the stdlib flag package does not do on its own. Everything after a
// bare "--" is positional.
func parseInterspersed(fset *flag.FlagSet, args []string) ([]string, error) {
	var pos, tail []string
	for i, a := range args {
		if a == "--" {
			args, tail = args[:i], args[i+1:]
			break
		}
	}
	for {
		if err := fset.Parse(args); err != nil {
			return nil, err
		}
		rest := fset.Args()
		if len(rest) == 0 {
			return append(pos, tail...), nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

// readValue reads a value from stdin, dropping one trailing newline so that
// `echo secret | envy set KEY --stdin` stores "secret".
func readValue(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxStdinValue+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxStdinValue {
		return nil, fmt.Errorf("value larger than %d bytes", maxStdinValue)
	}
	if n := len(b); n > 0 && b[n-1] == '\n' {
		b = b[:n-1]
		if n := len(b); n > 0 && b[n-1] == '\r' {
			b = b[:n-1]
		}
	}
	return b, nil
}
