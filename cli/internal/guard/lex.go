package guard

import "strings"

// A rough shell lexer: good enough to find simple commands, their words and
// redirect targets. It errs towards splitting more, which makes guard stricter.

type word struct {
	text     string
	redirect bool // target of <, >, >> and similar
}

type segment struct {
	words []word
	subst bool // contains $(...) or `...` inside double quotes
}

type heredoc struct {
	delim  string
	quoted bool // quoted delimiter: body is not expanded by the shell
}

type lexer struct {
	src       string
	segs      []segment
	cur       segment
	buf       strings.Builder
	inWord    bool
	quoted    bool
	redirNext bool
	hereNext  bool
	heredocs  []heredoc
}

func splitCommand(src string) []segment {
	l := &lexer{src: src}
	l.run()
	return l.segs
}

func (l *lexer) flushWord() {
	if !l.inWord {
		return
	}
	w := word{text: l.buf.String(), redirect: l.redirNext}
	if l.hereNext {
		l.heredocs = append(l.heredocs, heredoc{delim: w.text, quoted: l.quoted})
		l.hereNext, w.redirect = false, false
	}
	l.cur.words = append(l.cur.words, w)
	l.redirNext, l.inWord, l.quoted = false, false, false
	l.buf.Reset()
}

func (l *lexer) flushSeg() {
	l.flushWord()
	if len(l.cur.words) > 0 {
		l.segs = append(l.segs, l.cur)
	}
	l.cur = segment{}
}

func (l *lexer) run() {
	s := l.src
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			i++
			if s[i] != '\n' { // backslash-newline is a line continuation
				l.buf.WriteByte(s[i])
				l.inWord = true
			}
		case c == '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				j = len(s) - i - 1
			}
			l.buf.WriteString(s[i+1 : i+1+j])
			i += j + 1
			l.inWord, l.quoted = true, true
		case c == '"':
			j := i + 1
			for ; j < len(s) && s[j] != '"'; j++ {
				if s[j] == '\\' && j+1 < len(s) {
					j++
				} else if s[j] == '`' || (s[j] == '$' && j+1 < len(s) && s[j+1] == '(') {
					l.cur.subst = true
				}
				l.buf.WriteByte(s[j])
			}
			i = j
			l.inWord, l.quoted = true, true
		case c == ' ' || c == '\t' || c == '\r':
			l.flushWord()
		case c == '\n':
			l.flushSeg()
			i = l.skipHeredocs(i)
		case c == ';' || c == '&' || c == '|' || c == '(' || c == ')' || c == '`':
			l.flushSeg()
		case c == '$' && i+1 < len(s) && s[i+1] == '(':
			l.flushSeg()
			i++
		case c == '<' || c == '>':
			if l.inWord && isDigits(l.buf.String()) {
				l.buf.Reset() // file descriptor number, as in 2>
				l.inWord = false
			}
			l.flushWord()
			j := i
			for j+1 < len(s) && strings.IndexByte("<>&|", s[j+1]) >= 0 {
				j++
			}
			op := s[i : j+1]
			i = j
			if strings.HasPrefix(op, "<<") && op != "<<<" {
				if i+1 < len(s) && s[i+1] == '-' {
					i++
				}
				l.hereNext = true
			}
			l.redirNext = true
		default:
			l.buf.WriteByte(c)
			l.inWord = true
		}
	}
	l.flushSeg()
}

// skipHeredocs skips here-document bodies that start after the newline at
// i, since they are data, not commands. A body the shell would expand and
// that contains command substitution is lexed as commands instead.
func (l *lexer) skipHeredocs(i int) int {
	if len(l.heredocs) == 0 {
		return i
	}
	s, pos, risky := l.src, i+1, false
	for _, h := range l.heredocs {
		start := pos
		for pos < len(s) {
			end := strings.IndexByte(s[pos:], '\n')
			if end < 0 {
				end = len(s) - pos
			}
			line := s[pos : pos+end]
			pos += end + 1
			if strings.TrimLeft(line, "\t") == h.delim {
				break
			}
		}
		body := s[start:min(pos, len(s))]
		if !h.quoted && (strings.Contains(body, "$(") || strings.Contains(body, "`")) {
			risky = true
		}
	}
	l.heredocs = nil
	if risky {
		return i
	}
	return pos - 1
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
