package laravel

import (
	"iter"
	"strings"

	"github.com/Tusk-PHP/parser/token"
)

// lettersByRarity are the letters from the one PHP source has the fewest of to
// the most.
const lettersByRarity = "zqjxkwvybhgfmdpulcoinrsate"

// containsFold reports whether s contains lower, an ASCII lower-case
// string, ignoring the case of ASCII letters in s.
func containsFold(s, lower string) bool {
	for range foldMatches(s, lower) {
		return true
	}
	return false
}

// foldMatches yields the offsets where s has lower, an ASCII lower-case string
// with a letter in it, ignoring the case of ASCII letters in s. It goes from
// one appearance of lower's rarest letter to the next, as whole vendor folders
// are searched for names that few of their files have.
func foldMatches(s, lower string) iter.Seq[int] {
	return func(yield func(int) bool) {
		if len(s) < len(lower) {
			return
		}
		letter := lettersByRarity[strings.IndexAny(lettersByRarity, lower)]
		inLower := strings.IndexByte(lower, letter)
		small, capital := letterFinder{letter, -1}, letterFinder{letter - 'a' + 'A', -1}
		for from := inLower; ; {
			at := min(small.next(s, from), capital.next(s, from))
			start := at - inLower
			if start+len(lower) > len(s) {
				return
			}
			if token.EqualFold(s[start:start+len(lower)], lower) && !yield(start) {
				return
			}
			from = at + 1
		}
	}
}

// letterFinder finds a letter's appearances in a string from the first on. It
// remembers the last it found, so that looking for a rare letter each time a
// common one appears doesn't read the string again.
type letterFinder struct {
	letter byte
	at     int
}

// next returns the offset of the first appearance at from or later, or the
// string's length when there is none.
func (f *letterFinder) next(s string, from int) int {
	if f.at < from {
		if i := strings.IndexByte(s[from:], f.letter); i >= 0 {
			f.at = from + i
		} else {
			f.at = len(s)
		}
	}
	return f.at
}
