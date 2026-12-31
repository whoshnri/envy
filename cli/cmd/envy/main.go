// Command envy edits .env files without ever printing their values.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/whoshnri/envy/cli/internal/dotenv"
	"github.com/whoshnri/envy/cli/internal/flock"
	"github.com/whoshnri/envy/cli/internal/store"
)

var version = "dev" // overridden with -ldflags "-X main.version=..."

const (
	exitOK = iota
	exitErr
	exitUsage
	exitNotFound
	exitBusy
)

const maxStdinValue = 1 << 20

const usage = `envy - let agents edit .env files without exposing their values

Usage:
  envy set     KEY [VALUE] [flags]   add KEY, or update it if it exists
  envy replace KEY [VALUE] [flags]   update KEY; fails if it does not exist
  envy keys    [flags]               list key names (never values)
  envy version

Flags:
  -f, --file PATH         env file to operate on (default ".env")
      --stdin             read VALUE from stdin instead of an argument
      --timeout DURATION  how long to wait for the file lock (default 5s)

Use "--" before a VALUE that starts with "-":  envy set PORT -- -1

Exit codes:
  0 ok   1 error   2 usage   3 key not found   4 file busy or changed underneath
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}
	cmd, args := args[0], args[1:]

	fset := flag.NewFlagSet("envy "+cmd, flag.ContinueOnError)
	fset.SetOutput(io.Discard)
	var (
		file      string
		fromStdin bool
		timeout   time.Duration
	)
	fset.StringVar(&file, "f", ".env", "")
	fset.StringVar(&file, "file", ".env", "")
	fset.BoolVar(&fromStdin, "stdin", false, "")
	fset.DurationVar(&timeout, "timeout", 5*time.Second, "")

	fail := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "envy: "+format+"\n", a...)
		return code
	}

	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return exitOK
	case "version", "--version":
		fmt.Fprintln(stdout, version)
		return exitOK
	case "set", "replace", "keys":
	default:
		return fail(exitUsage, "unknown command %q (see 'envy help')", cmd)
	}

	pos, err := parseInterspersed(fset, args)
	if err != nil {
		return fail(exitUsage, "%v", err)
	}

	if cmd == "keys" {
		if len(pos) != 0 {
			return fail(exitUsage, "keys takes no arguments")
		}
		keys, err := store.Keys(file)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return fail(exitErr, "%s does not exist", file)
			}
			return fail(exitErr, "%v", err)
		}
		for _, k := range keys {
			fmt.Fprintln(stdout, k)
		}
		return exitOK
	}

	// set / replace
	var value []byte
	switch {
	case len(pos) == 2 && !fromStdin:
		value = []byte(pos[1])
	case len(pos) == 1 && fromStdin:
		if value, err = readValue(stdin); err != nil {
			return fail(exitErr, "reading stdin: %v", err)
		}
	case len(pos) == 1:
		return fail(exitUsage, "%s needs a VALUE argument or --stdin", cmd)
	default:
		return fail(exitUsage, "usage: envy %s KEY [VALUE] [--stdin] [-f FILE]", cmd)
	}
	defer clear(value)

	key := pos[0]
	mode := dotenv.Upsert
	if cmd == "replace" {
		mode = dotenv.ReplaceOnly
	}
	res, err := store.Apply(file, []dotenv.Edit{{Key: key, Value: value, Mode: mode}},
		store.Options{LockTimeout: timeout})
	switch {
	case err == nil:
	case errors.Is(err, dotenv.ErrInvalidKey):
		return fail(exitUsage, "%v", err)
	case errors.Is(err, store.ErrMissing):
		return fail(exitNotFound, "%s not found in %s (use 'envy set' to add it)", key, file)
	case errors.Is(err, flock.ErrTimeout):
		return fail(exitBusy, "%s is locked by another envy process (waited %s)", file, timeout)
	case errors.Is(err, store.ErrConflict):
		return fail(exitBusy, "%s: %v", file, err)
	default:
		return fail(exitErr, "%v", err)
	}

	r := res[0]
	switch r.Outcome {
	case dotenv.Added:
		fmt.Fprintf(stdout, "added %s to %s\n", key, file)
	case dotenv.Updated:
		if r.Occurrences > 1 {
			fmt.Fprintf(stdout, "updated %s in %s (%d occurrences)\n", key, file, r.Occurrences)
		} else {
			fmt.Fprintf(stdout, "updated %s in %s\n", key, file)
		}
	}
	return exitOK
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
