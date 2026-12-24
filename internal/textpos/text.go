package textpos

import (
	"os"
	"strings"
	"unsafe"
)

func hasLoneCR(text string) bool {
	for i := 0; ; {
		j := strings.IndexByte(text[i:], '\r')
		if j < 0 {
			return false
		}
		i += j + 1
		if i == len(text) || text[i] != '\n' {
			return true
		}
	}
}

// CoreText returns text with every lone \r turned into \n.
func CoreText(text string) string {
	if !hasLoneCR(text) {
		return text
	}
	b := []byte(text)
	fixLoneCRs(b)
	return unsafe.String(unsafe.SliceData(b), len(b))
}

// fixLoneCRs turns every lone \r in b into \n, in place.
func fixLoneCRs(b []byte) {
	for i, c := range b {
		if c == '\r' && (i+1 == len(b) || b[i+1] != '\n') {
			b[i] = '\n'
		}
	}
}

// ReadText reads the file at path as core text. The returned string shares
// the buffer os.ReadFile filled, without a second copy: nothing else holds
// that buffer, so it is never written to again.
func ReadText(path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	fixLoneCRs(content)
	return unsafe.String(unsafe.SliceData(content), len(content)), nil
}

// LineEnding is the line ending most of text's lines have: "\n", "\r\n" or a
// lone "\r". Between two that are as common it is the first of them in that
// order, so text without a line break has "\n", which PHP code is written
// with. Text has to be as the file or the editor has it: core text has no
// lone \r left to count.
func LineEnding(text string) string {
	cr := strings.Count(text, "\r")
	if cr == 0 {
		return "\n"
	}
	crlf := strings.Count(text, "\r\n")
	cr -= crlf
	switch lf := strings.Count(text, "\n") - crlf; {
	case lf >= crlf && lf >= cr:
		return "\n"
	case crlf >= cr:
		return "\r\n"
	}
	return "\r"
}

// WithLineEnding returns text with ending in place of every \n that isn't
// part of a \r\n, which is a line ending the text already has from a file.
func WithLineEnding(text, ending string) string {
	if ending == "\n" || strings.IndexByte(text, '\n') < 0 {
		return text
	}
	var b strings.Builder
	b.Grow(len(text) + strings.Count(text, "\n")*(len(ending)-1))
	from := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' && (i == 0 || text[i-1] != '\r') {
			b.WriteString(text[from:i])
			b.WriteString(ending)
			from = i + 1
		}
	}
	b.WriteString(text[from:])
	return b.String()
}
