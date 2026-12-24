package diagnostics

import (
	"strings"
	"unicode/utf8"
)

// placeIn returns the findings diags, worked out for source, at their places
// in text, an edited version of it. A finding moves with its lines; one with
// a line that was edited, deleted or split by a new line has no place in text
// and is left out, as is one about the whole file. Undoing the edits brings
// them back, as diags itself is never changed.
//
// It costs a line diff of the two, and nothing without findings or edits.
func placeIn(text, source string, diags []Diagnostic) []Diagnostic {
	if len(diags) == 0 || text == source {
		return diags
	}
	if !utf8.ValidString(source) {
		// A file in another encoding, read from disk: the editor sends its
		// text decoded, so only what is ASCII can be compared.
		source, text = asciiOnly(source), asciiOnly(text)
	}
	saved := comparableLines(source)
	hunks := changedLines(saved, comparableLines(text))
	if len(hunks) == 0 {
		return diags
	}
	placed := make([]Diagnostic, 0, len(diags))
	for _, d := range diags {
		first, last := d.Range.Start.Line, d.Range.End.Line
		if last > first && d.Range.End.Character == 0 {
			last-- // it ends with the line break of the line before
		}
		last = max(first, last)
		if d.wholeFile || last >= len(saved) {
			continue
		}
		if shift, unchanged := lineShift(hunks, first, last); unchanged {
			d.Range.Start.Line += shift
			d.Range.End.Line += shift
			placed = append(placed, d)
		}
	}
	return placed
}

// lineShift is how far the hunks move lines first to last, and whether they
// leave those lines as they were, next to each other.
func lineShift(hunks []lineHunk, first, last int) (shift int, unchanged bool) {
	for _, h := range hunks {
		if h.aStart > last {
			break
		}
		if h.aEnd > first {
			return 0, false
		}
		shift = h.bEnd - h.aEnd
	}
	return shift, true
}

// comparableLines are the lines of text without their line breaks or a byte
// order mark: an editor may send neither as they are on disk, where the
// external tools read the file.
func comparableLines(text string) []string {
	lines := strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

func asciiOnly(text string) string {
	ascii := make([]byte, 0, len(text))
	for i := 0; i < len(text); i++ {
		if text[i] < utf8.RuneSelf {
			ascii = append(ascii, text[i])
		}
	}
	return string(ascii)
}
