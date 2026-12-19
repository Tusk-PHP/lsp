package token

// PHP compares class, function and method names case-insensitively,
// folding ASCII letters only: "Ä" and "ä" are different names. These helpers are
// the one way names are folded; strings.ToLower and strings.EqualFold fold Unicode
// and must not be used on PHP names.

// FoldKey writes the folded form of s into buf when it fits, so a lookup key can
// be built without allocating.
func FoldKey(buf *[64]byte, s string) []byte {
	out := buf[:0]
	if len(s) > len(buf) {
		out = make([]byte, 0, len(s))
	}
	for i := 0; i < len(s); i++ {
		out = append(out, LowerASCII(s[i]))
	}
	return out
}

// FoldName returns s with ASCII letters lowercased, without allocating when s has
// no uppercase ASCII letter.
func FoldName(s string) string {
	for i := 0; i < len(s); i++ {
		if 'A' <= s[i] && s[i] <= 'Z' {
			var buf [64]byte
			return string(FoldKey(&buf, s))
		}
	}
	return s
}

// EqualFold reports whether a and b are the same PHP name.
func EqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca == cb {
			continue
		}
		// Bytes that differ only in bit 0x20 are the same letter in two cases.
		if lc := ca | 0x20; lc != cb|0x20 || lc < 'a' || lc > 'z' {
			return false
		}
	}
	return true
}

// HasPrefixFold reports whether s starts with prefix as a PHP name.
func HasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && EqualFold(s[:len(prefix)], prefix)
}

// LowerASCII lowercases one ASCII letter and leaves every other byte alone.
func LowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}
