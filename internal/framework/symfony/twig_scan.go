package symfony

import (
	"regexp"
	"strings"
)

// The parts of Twig's syntax needed to tell the variable and member under
// the cursor and what `for` and `set` declare: the `{{ … }}` and `{% … %}`
// tags of a template and the tokens in them. Tags can be half typed: one
// that isn't closed ends where the next begins.

type twigKind uint8

const (
	twigPunct twigKind = iota
	twigName
	twigNumber
	twigString
)

type twigToken struct {
	kind       twigKind
	start, end int
}

// twigTag is a tag: `{{ … }}`, or `{% … %}` when block is set. start and end
// are where what is between its delimiters is.
type twigTag struct {
	src        string
	start, end int
	block      bool
	closed     bool
	toks       []twigToken
}

func (t twigTag) text(i int) string {
	if i < 0 || i >= len(t.toks) {
		return ""
	}
	return t.src[t.toks[i].start:t.toks[i].end]
}

// is reports whether token i is the operator, bracket or word s.
func (t twigTag) is(i int, s string) bool {
	return t.text(i) == s // a string token has its quotes, so it never is one
}

func (t twigTag) isName(i int) bool {
	return i >= 0 && i < len(t.toks) && t.toks[i].kind == twigName
}

// name is a block tag's name, such as `for`.
func (t twigTag) name() string {
	if !t.block || !t.isName(0) {
		return ""
	}
	return t.text(0)
}

var twigVerbatimEnd = regexp.MustCompile(`\{%[-~]?\s*end(?:verbatim|raw)\b`)

// scanTwig calls visit with each tag of a template, in order, until it
// returns false. Comments and what {% verbatim %} holds are skipped.
func scanTwig(src string, visit func(twigTag) bool) {
	for i := 0; ; {
		open := strings.IndexByte(src[i:], '{')
		if open < 0 || i+open+1 >= len(src) {
			return
		}
		i += open
		switch src[i+1] {
		case '#':
			end := strings.Index(src[i+2:], "#}")
			if end < 0 {
				return
			}
			i += 2 + end + 2
		case '{', '%':
			tag, next := readTwigTag(src, i+2, src[i+1] == '%')
			if !visit(tag) {
				return
			}
			i = next
			if name := tag.name(); name == "verbatim" || name == "raw" {
				end := twigVerbatimEnd.FindStringIndex(src[i:])
				if end == nil {
					return
				}
				i += end[0]
			}
		default:
			i++
		}
	}
}

// twigOperators are the operators of more than one character, the longest
// first where one starts another.
var twigOperators = []string{"<=>", "...", "===", "!==", "=>", "==", "!=", "<=", ">=", "??", "?.", "?:", "..", "**", "//", "&&", "||"}

// readTwigTag reads the tag whose content starts at i, and returns where to
// go on from.
func readTwigTag(src string, i int, block bool) (tag twigTag, next int) {
	if i < len(src) && (src[i] == '-' || src[i] == '~') {
		i++
	}
	tag = twigTag{src: src, start: i, block: block}
	closer := "}}"
	if block {
		closer = "%}"
	}
	braces := 0
	add := func(kind twigKind, end int) {
		tag.toks = append(tag.toks, twigToken{kind: kind, start: i, end: end})
		i = end
	}
	for i < len(src) {
		c, rest := src[i], src[i:]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case braces == 0 && strings.HasPrefix(rest, closer):
			tag.end, tag.closed = i, true
			return tag, i + 2
		case (c == '-' || c == '~') && strings.HasPrefix(rest[1:], closer):
			tag.end, tag.closed = i, true
			return tag, i + 3
		case opensTwigTag(rest):
			tag.end = i
			return tag, i
		case c == '#':
			end := strings.IndexByte(rest, '\n')
			if end < 0 {
				end = len(rest)
			}
			i += end
		case c == '\'' || c == '"':
			add(twigString, i+twigStringLen(rest))
		case isTwigNameByte(c) && !isDigit(c):
			end := i + 1
			for end < len(src) && isTwigNameByte(src[end]) {
				end++
			}
			add(twigName, end)
		case isDigit(c):
			end := i + 1
			for end < len(src) && (isDigit(src[end]) || src[end] == '.' && end+1 < len(src) && isDigit(src[end+1])) {
				end++
			}
			add(twigNumber, end)
		default:
			end := i + 1
			for _, op := range twigOperators {
				if strings.HasPrefix(rest, op) {
					end = i + len(op)
					break
				}
			}
			switch c {
			case '{':
				braces++
			case '}':
				braces = max(braces-1, 0)
			}
			add(twigPunct, end)
		}
	}
	tag.end = len(src)
	return tag, len(src)
}

func opensTwigTag(s string) bool {
	return len(s) > 1 && s[0] == '{' && (s[1] == '{' || s[1] == '%' || s[1] == '#')
}

// twigStringLen is the length of the string s starts with, quotes included.
// One with no closing quote before the tag it's in seems to end is taken to
// be half typed, and ends with its line.
func twigStringLen(s string) int {
	line := 0
	for i := 1; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++
		case s[i] == s[0]:
			return i + 1
		case s[i] == '\n' && line == 0:
			line = i
			if strings.Contains(s[:i], "}}") || strings.Contains(s[:i], "%}") {
				return line
			}
		case line > 0 && opensTwigTag(s[i:]):
			return line
		}
	}
	if line > 0 {
		return line
	}
	return len(s)
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func isTwigNameByte(c byte) bool {
	return c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c >= 0x80 || isDigit(c)
}

// isTwigVarName reports whether a template can read the variable name.
func isTwigVarName(name string) bool {
	if name == "" || isDigit(name[0]) {
		return false
	}
	for i := 0; i < len(name); i++ {
		if !isTwigNameByte(name[i]) {
			return false
		}
	}
	return true
}
