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
)

type Edit struct {
	Key   string
	Value []byte
	Mode  Mode
}

type Outcome int

const (
	Missing Outcome = iota
	Updated
	Added
)

type Result struct {
	Key         string
	Outcome     Outcome
	Occurrences int // how many existing assignments were rewritten
}

// Rewrite streams r to w, applying edits. Memory use is one entry plus the
// edit set, regardless of file size. Every occurrence of an edited key is
// rewritten so the effective value is the new one even with duplicates.
//
// Rewrite still writes the full output when a ReplaceOnly key is Missing;
// the caller decides whether to commit it.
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
		v, err := EncodeValue(e.Value)
		if err != nil {
			return nil, fmt.Errorf("key %s: %w", e.Key, err)
		}
		idx[e.Key], enc[i], res[i].Key = i, v, e.Key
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
		if k, ok := idx[e.Key]; ok && e.Key != "" {
			bw.Write(e.Raw[:e.valStart])
			bw.Write(enc[k])
			if e.valEnd < len(e.Raw) && e.Raw[e.valEnd] == '#' {
				bw.WriteByte(' ') // keep an inline comment from fusing with the value
			}
			bw.Write(e.Raw[e.valEnd:])
			res[k].Occurrences++
		} else {
			bw.Write(e.Raw)
		}
		endsNL, empty = e.Raw[len(e.Raw)-1] == '\n', false
	}

	eol := rd.EOL()
	for k, e := range edits {
		switch {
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
