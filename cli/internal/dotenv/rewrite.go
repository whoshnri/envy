package dotenv

import (
	"bufio"
	"fmt"
	"io"
)

type Mode int

const (
	Upsert      Mode = iota // update if present, append if absent
	ReplaceOnly             // update if present, report Missing if absent
	Delete                  // remove every occurrence, report Missing if absent
)

type Edit struct {
	Key   string
	Value []byte
	Mode  Mode
	// Encoded means Value is already in file syntax (quotes included), as
	// returned by Lookup, and is written verbatim. Used to copy a value
	// between files without decoding it.
	Encoded bool
}

type Outcome int

const (
	Missing Outcome = iota
	Updated
	Added
	Deleted
)

type Result struct {
	Key         string
	Outcome     Outcome
	Occurrences int // how many existing assignments were rewritten or removed
}

// Rewrite streams r to w, applying edits. Memory use is one entry plus the
// edit set, regardless of file size. Every occurrence of an edited key is
// rewritten (or removed) so the effective state matches the edit even when
// the file has duplicates.
//
// Rewrite still writes the full output when a key is Missing; the caller
// decides whether to commit it.
func Rewrite(r io.Reader, w io.Writer, edits []Edit) ([]Result, error) {
	idx := make(map[string]int, len(edits))
	enc := make([][]byte, len(edits))
	res := make([]Result, len(edits))
	for i, e := range edits {
		if err := ValidateKey(e.Key); err != nil {
			return nil, err
		}
		if _, dup := idx[e.Key]; dup {
			return nil, fmt.Errorf("key %s given more than once", e.Key)
		}
		idx[e.Key], res[i].Key = i, e.Key
		switch {
		case e.Mode == Delete:
		case e.Encoded:
			enc[i] = e.Value
		default:
			v, err := EncodeValue(e.Value)
			if err != nil {
				return nil, fmt.Errorf("key %s: %w", e.Key, err)
			}
			enc[i] = v
		}
	}

	bw := bufio.NewWriterSize(w, 32<<10)
	rd := NewReader(r)
	endsNL, empty := true, true
	for {
		e, err := rd.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		k, ok := idx[e.Key]
		switch {
		case !ok || e.Key == "":
			bw.Write(e.Raw)
		case edits[k].Mode == Delete:
			res[k].Occurrences++
			continue // drop the entry, including all lines of a multi-line value
		default:
			bw.Write(e.Raw[:e.valStart])
			bw.Write(enc[k])
			if e.valEnd < len(e.Raw) && e.Raw[e.valEnd] == '#' {
				bw.WriteByte(' ') // keep an inline comment from fusing with the value
			}
			bw.Write(e.Raw[e.valEnd:])
			res[k].Occurrences++
		}
		endsNL, empty = e.Raw[len(e.Raw)-1] == '\n', false
	}

	eol := rd.EOL()
	for k, e := range edits {
		switch {
		case res[k].Occurrences > 0 && e.Mode == Delete:
			res[k].Outcome = Deleted
		case res[k].Occurrences > 0:
			res[k].Outcome = Updated
		case e.Mode == Upsert:
			if !empty && !endsNL {
				bw.WriteString(eol)
			}
			bw.WriteString(e.Key)
			bw.WriteByte('=')
			bw.Write(enc[k])
			bw.WriteString(eol)
			endsNL, empty = true, false
			res[k].Outcome = Added
		default:
			res[k].Outcome = Missing
		}
	}
	if err := bw.Flush(); err != nil {
		return nil, err
	}
	return res, nil
}

// Keys returns the distinct key names in file order. Values are never
// retained beyond the entry currently being scanned.
func Keys(r io.Reader) ([]string, error) {
	rd := NewReader(r)
	seen := map[string]bool{}
	var keys []string
	for {
		e, err := rd.Next()
		if err == io.EOF {
			return keys, nil
		}
		if err != nil {
			return nil, err
		}
		if e.Key != "" && !seen[e.Key] {
			seen[e.Key] = true
			keys = append(keys, e.Key)
		}
	}
}

// Lookup returns the effective value of key exactly as written in the file
// (quotes included), using the last occurrence as dotenv loaders do. The
// result must never be printed; it exists to be checked for emptiness or
// passed back to Rewrite as an Encoded edit.
func Lookup(r io.Reader, key string) (raw []byte, found bool, err error) {
	rd := NewReader(r)
	for {
		e, err := rd.Next()
		if err == io.EOF {
			return raw, found, nil
		}
		if err != nil {
			clear(raw)
			return nil, false, err
		}
		if e.Key == key {
			clear(raw)
			raw, found = e.Raw[e.valStart:e.valEnd], true
		} else {
			clear(e.Raw)
		}
	}
}

// IsEmpty reports whether a raw value from Lookup is empty: nothing at all,
// or a pair of matching quotes with nothing between them.
func IsEmpty(raw []byte) bool {
	return len(raw) == 0 || (len(raw) == 2 && isQuote(raw[0]) && raw[1] == raw[0])
}
