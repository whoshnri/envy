package dotenv

import (
	"bytes"
	"errors"
	"fmt"
)

var ErrInvalidKey = errors.New("invalid key")

// ValidateKey accepts keys of the form [A-Za-z_][A-Za-z0-9_.-]*.
func ValidateKey(k string) error {
	if k == "" {
		return fmt.Errorf("%w: empty", ErrInvalidKey)
	}
	c := k[0]
	if !(c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) {
		return fmt.Errorf("%w %q: must start with a letter or underscore", ErrInvalidKey, k)
	}
	for i := 1; i < len(k); i++ {
		if !isKeyByte(k[i]) {
			return fmt.Errorf("%w %q: only letters, digits, '_', '.' and '-' are allowed", ErrInvalidKey, k)
		}
	}
	return nil
}

// EncodeValue picks the least surprising quoting for v:
//   - bare, when it only contains characters no dotenv parser treats specially
//   - 'single quoted' (literal, no ${} expansion) when it has no ' or newline
//   - "double quoted" with \\ \" \n \r escapes otherwise
func EncodeValue(v []byte) ([]byte, error) {
	if bytes.IndexByte(v, 0) >= 0 {
		return nil, errors.New("value contains a NUL byte")
	}
	if allSafe(v) {
		return v, nil
	}
	if bytes.IndexAny(v, "'\n\r") < 0 {
		out := make([]byte, 0, len(v)+2)
		out = append(out, '\'')
		out = append(out, v...)
		return append(out, '\''), nil
	}
	out := make([]byte, 0, len(v)+8)
	out = append(out, '"')
	for _, c := range v {
		switch c {
		case '\\':
			out = append(out, '\\', '\\')
		case '"':
			out = append(out, '\\', '"')
		case '\n':
			out = append(out, '\\', 'n')
		case '\r':
			out = append(out, '\\', 'r')
		default:
			out = append(out, c)
		}
	}
	return append(out, '"'), nil
}

func allSafe(v []byte) bool {
	for _, c := range v {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case bytes.IndexByte([]byte("_-./:@+,%="), c) >= 0:
		default:
			return false
		}
	}
	return true
}
