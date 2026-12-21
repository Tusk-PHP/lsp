package symfony

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// ServiceReference is a reference to a service in a YAML services file,
// `@id` (or `@?id`, the optional form), with the cursor in its id.
type ServiceReference struct {
	// Name is the whole id, and Partial the part of it before the cursor.
	Name, Partial string
}

// YAMLServiceIn reads the service reference at pos in a YAML document, as
// YAMLServiceAt does for its line.
func YAMLServiceIn(source string, pos textpos.Position) (*ServiceReference, bool) {
	for line := 0; line < pos.Line; line++ {
		i := strings.IndexByte(source, '\n')
		if i < 0 {
			return nil, false
		}
		source = source[i+1:]
	}
	if i := strings.IndexByte(source, '\n'); i >= 0 {
		source = source[:i]
	}
	return YAMLServiceAt(source, pos.Character)
}

// YAMLServiceAt reads the `@id` service reference whose id byte column col
// of a YAML line is in, or just after its `@`: a scalar of its own, plain or
// quoted, such as an argument, an alias's target or an inline list's item.
// `@@` is an escaped `@`, not a reference; a comment gives false.
func YAMLServiceAt(line string, col int) (*ServiceReference, bool) {
	line = strings.TrimSuffix(line, "\r")
	if col < 0 || col > len(line) {
		return nil, false
	}
	start := col
	for start > 0 && isServiceIDByte(line[start-1]) {
		start--
	}
	at := start - 1
	if at >= 0 && line[at] == '?' {
		at--
	}
	if at < 0 || line[at] != '@' {
		return nil, false
	}
	// The `@` starts the scalar: after a space, a quote, or a list's
	// bracket or comma.
	if at > 0 && strings.IndexByte(" \t'\"[,", line[at-1]) < 0 {
		return nil, false
	}
	if inComment(line[:at]) {
		return nil, false
	}
	end := col
	for end < len(line) && isServiceIDByte(line[end]) {
		end++
	}
	return &ServiceReference{Name: line[start:end], Partial: line[start:col]}, true
}

// isServiceIDByte reports whether c may be in a service id: a class name's
// characters, and the dots and dashes of a dotted id.
func isServiceIDByte(c byte) bool {
	return c == '.' || c == '_' || c == '-' || c == '\\' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// inComment reports whether the end of prefix, a line's start, is in a
// comment: a `#` after whitespace, outside quotes.
func inComment(prefix string) bool {
	var quote byte
	for i := 0; i < len(prefix); i++ {
		c := prefix[i]
		switch {
		case quote == '"' && c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '#' && (i == 0 || prefix[i-1] == ' ' || prefix[i-1] == '\t'):
			return true
		}
	}
	return false
}
