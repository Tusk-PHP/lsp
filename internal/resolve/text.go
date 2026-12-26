package resolve

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// IsWordChar returns true if the byte is a valid PHP identifier character
// (letters, digits, underscore, bytes 0x80-0xff, backslash).
func IsWordChar(ch byte) bool {
	return parser.IsIdentByte(ch) || ch == '\\'
}

// SplitLines splits source into lines. Use this once per request,
// then pass the result to LineAt/WordAt to avoid repeated splitting.
func SplitLines(source string) []string {
	return strings.Split(source, "\n")
}

// LineAt returns the line at the given 0-based index from pre-split lines.
func LineAt(lines []string, line int) string {
	if line >= 0 && line < len(lines) {
		return lines[line]
	}
	return ""
}

// GetLineAt returns the line at the given 0-based line number.
func GetLineAt(source string, line int) string {
	return LineAt(SplitLines(source), line)
}

// WordAt extracts the word at the given position from pre-split lines,
// including $ prefix for variables.
func WordAt(lines []string, pos textpos.Position) string {
	if pos.Line < 0 || pos.Line >= len(lines) {
		return ""
	}
	line := lines[pos.Line]
	if pos.Character > len(line) {
		return ""
	}
	ch := pos.Character
	if ch < len(line) && line[ch] == '$' {
		start := ch
		end := ch + 1
		for end < len(line) && IsWordChar(line[end]) {
			end++
		}
		if end > start+1 {
			return line[start:end]
		}
		return ""
	}
	start := pos.Character
	for start > 0 && IsWordChar(line[start-1]) {
		start--
	}
	if start > 0 && line[start-1] == '$' {
		start--
	}
	end := pos.Character
	for end < len(line) && IsWordChar(line[end]) {
		end++
	}
	if start >= end {
		return ""
	}
	return line[start:end]
}

// GetWordAt extracts the word at the given position, including $ prefix for variables.
func GetWordAt(source string, pos textpos.Position) string {
	return WordAt(SplitLines(source), pos)
}
