// Package dotenv tokenizes and rewrites .env files as a stream.
//
// There is no intermediate document: the file is read one entry at a time,
// each entry is either copied through byte for byte or has only its value
// spliced out and replaced, and the result is written straight to the output.
// Comments, blank lines, ordering, `export` prefixes, quoting of untouched
// entries and line endings are all preserved.
package dotenv

import (
	"bufio"
	"fmt"
	"io"
)

// Entry is one logical unit of a .env file: a variable assignment (which may
// span several physical lines when its value is quoted) or a line that is
// passed through untouched (blank, comment, or anything unparseable).
type Entry struct {
	Raw  []byte // exact bytes from the file, including the line ending(s)
	Key  string // empty for pass-through entries
	Line int    // 1-based line number where the entry starts

	// Raw[valStart:valEnd] is the value as written (quotes included).
	// Everything before it (indent, `export`, key, `=`) and after it
	// (inline comment, line ending) is kept when the value is replaced.
	valStart, valEnd int
}

// SyntaxError reports a malformed entry. It deliberately carries only the
// line number and key name, never any part of the value.
type SyntaxError struct {
	Line int
	Key  string
	Msg  string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("line %d: %s for key %s", e.Line, e.Msg, e.Key)
}

// Reader yields Entries from an underlying reader.
type Reader struct {
	br   *bufio.Reader
	line int
	eol  string
}

func NewReader(r io.Reader) *Reader {
	return &Reader{br: bufio.NewReaderSize(r, 32<<10)}
}

// EOL returns the line ending used by the file ("\n" or "\r\n"), defaulting
// to "\n" when no complete line has been seen yet.
func (r *Reader) EOL() string {
	if r.eol == "" {
		return "\n"
	}
	return r.eol
}

// readLine returns one physical line including its terminator. Unlike
// bufio.Scanner it has no maximum line length, which matters for long values
// such as inline certificates.
func (r *Reader) readLine() ([]byte, error) {
	b, err := r.br.ReadBytes('\n')
	if len(b) == 0 {
		return nil, err // io.EOF or a real error
	}
	r.line++
	if r.eol == "" && b[len(b)-1] == '\n' {
		if len(b) >= 2 && b[len(b)-2] == '\r' {
			r.eol = "\r\n"
		} else {
			r.eol = "\n"
		}
	}
	if err == io.EOF {
		err = nil // final line without a trailing newline
	}
	return b, err
}

// Next returns the next entry, or io.EOF when the input is exhausted.
func (r *Reader) Next() (*Entry, error) {
	raw, err := r.readLine()
	if err != nil {
		return nil, err
	}
	e := &Entry{Raw: raw, Line: r.line}

	i := skipWS(raw, 0)
	if i >= len(raw) || raw[i] == '#' || raw[i] == '\n' || raw[i] == '\r' {
		return e, nil
	}
	if hasWord(raw[i:], "export") {
		i = skipWS(raw, i+len("export"))
	}
	ks := i
	for i < len(raw) && isKeyByte(raw[i]) {
		i++
	}
	ke := i
	i = skipWS(raw, i)
	if ke == ks || i >= len(raw) || raw[i] != '=' {
		return e, nil // not an assignment; keep verbatim
	}
	eq := i
	key := string(raw[ks:ke])
	i = skipWS(raw, eq+1)
	e.valStart = i

	if i < len(raw) && isQuote(raw[i]) {
		q := raw[i]
		from := i + 1
		for {
			if end, ok := findClose(raw, from, q); ok {
				e.valEnd = end + 1
				break
			}
			more, err := r.readLine()
			if err == io.EOF {
				return nil, &SyntaxError{Line: e.Line, Key: key, Msg: "unterminated quoted value"}
			}
			if err != nil {
				return nil, err
			}
			from = len(raw)
			raw = append(raw, more...)
		}
		e.Raw = raw
	} else {
		// Unquoted: runs to end of line, or to a '#' preceded by whitespace
		// (which starts an inline comment). Trailing whitespace is not value.
		end := i
		for j := i; j < len(raw) && raw[j] != '\n' && raw[j] != '\r'; j++ {
			if raw[j] == '#' && j > eq+1 && isWS(raw[j-1]) {
				break
			}
			if !isWS(raw[j]) {
				end = j + 1
			}
		}
		e.valEnd = end
	}
	e.Key = key
	return e, nil
}

func findClose(b []byte, from int, q byte) (int, bool) {
	for k := from; k < len(b); k++ {
		if q == '"' && b[k] == '\\' {
			k++ // skip escaped byte
			continue
		}
		if b[k] == q {
			return k, true
		}
	}
	return 0, false
}

func skipWS(b []byte, i int) int {
	for i < len(b) && isWS(b[i]) {
		i++
	}
	return i
}

func hasWord(b []byte, w string) bool {
	return len(b) > len(w) && string(b[:len(w)]) == w && isWS(b[len(w)])
}

func isWS(c byte) bool    { return c == ' ' || c == '\t' }
func isQuote(c byte) bool { return c == '"' || c == '\'' || c == '`' }

func isKeyByte(c byte) bool {
	return c == '_' || c == '.' || c == '-' ||
		(c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}
