package diagnostics

import "github.com/Tusk-PHP/lsp/internal/textpos"

// TextEdit replaces Range of a document's text with NewText. Columns are
// bytes; a transport converts them for its client.
type TextEdit struct {
	Range   textpos.Range
	NewText string
}

// maxDiffSteps bounds the line diff: past this many differing lines the
// changed region is replaced in one edit instead, which keeps the diff's
// memory, quadratic in the differences, small.
const maxDiffSteps = 1000

// FormatEdits returns the edits that turn source into formatted, one for each
// run of changed lines, so the editor keeps the cursor, folds and marks in
// the lines a formatter left alone. Lines end at \n, \r\n or a lone \r, as
// the LSP counts them.
func FormatEdits(source, formatted string) []TextEdit {
	if source == formatted {
		return nil
	}
	a, b := splitLinesKeepEnds(source), splitLinesKeepEnds(formatted)
	hunks := changedLines(a, b)
	edits := make([]TextEdit, 0, len(hunks))
	for _, h := range hunks {
		edits = append(edits, TextEdit{
			Range:   textpos.Range{Start: linesEnd(a, h.aStart), End: linesEnd(a, h.aEnd)},
			NewText: joinLines(b[h.bStart:h.bEnd]),
		})
	}
	return edits
}

// linesEnd is the position just after the first n lines: the start of line
// n, or the end of the text when its last line has no line break.
func linesEnd(lines []string, n int) textpos.Position {
	if n > 0 && n == len(lines) {
		if last := lines[n-1]; !endsWithLineBreak(last) {
			return textpos.Position{Line: n - 1, Character: len(last)}
		}
	}
	return textpos.Position{Line: n}
}

func endsWithLineBreak(line string) bool {
	return line != "" && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r')
}

func joinLines(lines []string) string {
	n := 0
	for _, l := range lines {
		n += len(l)
	}
	buf := make([]byte, 0, n)
	for _, l := range lines {
		buf = append(buf, l...)
	}
	return string(buf)
}

func splitLinesKeepEnds(text string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\n':
			lines = append(lines, text[start:i+1])
			start = i + 1
		case '\r':
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
			lines = append(lines, text[start:i+1])
			start = i + 1
		}
	}
	if start < len(text) {
		lines = append(lines, text[start:])
	}
	return lines
}

// lineHunk replaces lines a[aStart:aEnd] with b[bStart:bEnd].
type lineHunk struct{ aStart, aEnd, bStart, bEnd int }

// changedLines are the runs of lines that differ between a and b, none when
// they are the same. Past maxDiffSteps differing lines it is one run, from the
// first difference to the last.
func changedLines(a, b []string) []lineHunk {
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	a, b = a[prefix:len(a)-suffix], b[prefix:len(b)-suffix]
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	hunks := lineHunks(a, b)
	for i := range hunks {
		hunks[i].aStart += prefix
		hunks[i].aEnd += prefix
		hunks[i].bStart += prefix
		hunks[i].bEnd += prefix
	}
	return hunks
}

// lineHunks is a shortest line diff of a and b (Myers), which differ, as runs
// of changed lines. Past maxDiffSteps differences it gives up and replaces all of a.
func lineHunks(a, b []string) []lineHunk {
	n, m := len(a), len(b)
	whole := []lineHunk{{0, n, 0, m}}
	if n == 0 || m == 0 {
		return whole
	}
	limit := min(n+m, maxDiffSteps)
	off := limit + 1
	v := make([]int, 2*limit+3)
	// trace[d] holds v[k] for k in [-d, d] after step d.
	var trace [][]int
	end := -1
	for d := 0; d <= limit && end < 0; d++ {
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				end = d
				break
			}
		}
		trace = append(trace, append([]int(nil), v[off-d:off+d+1]...))
	}
	if end < 0 {
		return whole
	}

	deleted, inserted := make([]bool, n), make([]bool, m)
	x, y := n, m
	for d := end; d > 0; d-- {
		prev := trace[d-1]
		at := func(k int) int { return prev[k+d-1] }
		k := x - y
		var prevK int
		if k == -d || (k != d && at(k-1) < at(k+1)) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := at(prevK)
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
		}
		if prevK == k+1 {
			inserted[prevY] = true
		} else {
			deleted[prevX] = true
		}
		x, y = prevX, prevY
	}

	var hunks []lineHunk
	i, j := 0, 0
	for i < n || j < m {
		if (i < n && deleted[i]) || (j < m && inserted[j]) {
			h := lineHunk{aStart: i, bStart: j}
			for i < n && deleted[i] {
				i++
			}
			for j < m && inserted[j] {
				j++
			}
			h.aEnd, h.bEnd = i, j
			hunks = append(hunks, h)
			continue
		}
		i++
		j++
	}
	return hunks
}
