package diagnostics

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// applyEdits applies non-overlapping edits, in order, to text whose lines end
// as splitLinesKeepEnds counts them.
func applyEdits(t *testing.T, text string, edits []TextEdit) string {
	t.Helper()
	lines := splitLinesKeepEnds(text)
	offset := func(p textpos.Position) int {
		off := 0
		for i := 0; i < p.Line && i < len(lines); i++ {
			off += len(lines[i])
		}
		return off + p.Character
	}
	var b strings.Builder
	last := 0
	for _, e := range edits {
		start, end := offset(e.Range.Start), offset(e.Range.End)
		if start < last || end < start || end > len(text) {
			t.Fatalf("edit %+v overlaps the previous one or leaves the text (%d..%d, last %d, len %d)", e, start, end, last, len(text))
		}
		b.WriteString(text[last:start])
		b.WriteString(e.NewText)
		last = end
	}
	b.WriteString(text[last:])
	return b.String()
}

func TestFormatEditsTouchOnlyTheChangedLines(t *testing.T) {
	source := "<?php\n\nfunction a( $x ) {\n    return $x;\n}\n\nfunction b() {\n  return array();\n}\n"
	formatted := "<?php\n\nfunction a($x)\n{\n    return $x;\n}\n\nfunction b()\n{\n    return [];\n}\n"
	edits := FormatEdits(source, formatted)
	if got := applyEdits(t, source, edits); got != formatted {
		t.Fatalf("the edits give %q, want %q", got, formatted)
	}
	want := []TextEdit{
		{Range: textpos.Range{Start: textpos.Position{Line: 2}, End: textpos.Position{Line: 3}}, NewText: "function a($x)\n{\n"},
		{Range: textpos.Range{Start: textpos.Position{Line: 6}, End: textpos.Position{Line: 8}}, NewText: "function b()\n{\n    return [];\n"},
	}
	if len(edits) != len(want) {
		t.Fatalf("got %+v, want one edit per run of changed lines %+v", edits, want)
	}
	for i := range want {
		if edits[i] != want[i] {
			t.Errorf("edit %d is %+v, want %+v", i, edits[i], want[i])
		}
	}
}

func TestFormatEditsOfTheSameTextAreNone(t *testing.T) {
	if edits := FormatEdits("<?php\necho 1;\n", "<?php\necho 1;\n"); edits != nil {
		t.Errorf("unchanged text needs no edits, got %+v", edits)
	}
}

func TestFormatEditsAtTheEndOfTheText(t *testing.T) {
	for _, c := range []struct{ name, source, formatted string }{
		{"a final line break added", "<?php\necho 1;", "<?php\necho 1;\n"},
		{"trailing lines removed", "<?php\necho 1;\n\n\n", "<?php\necho 1;\n"},
		{"the last line without a break removed", "<?php\necho 1;\n  ", "<?php\necho 1;\n"},
		{"lines appended", "<?php\n", "<?php\n\necho 1;\n"},
		{"everything replaced", "a", "b"},
		{"emptied", "<?php\n", ""},
		{"from nothing", "", "<?php\n"},
		{"CRLF to LF", "<?php\r\necho 1;\r\n", "<?php\necho 1;\n"},
		{"lone CR lines", "<?php\recho  1;\recho 2;\r", "<?php\recho 1;\recho 2;\r"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := applyEdits(t, c.source, FormatEdits(c.source, c.formatted)); got != c.formatted {
				t.Errorf("the edits give %q, want %q", got, c.formatted)
			}
		})
	}
}

func TestFormatEditsOfLoneCRLinesCountThemAsTheLSPDoes(t *testing.T) {
	edits := FormatEdits("<?php\recho  1;\r", "<?php\recho 1;\r")
	want := TextEdit{Range: textpos.Range{Start: textpos.Position{Line: 1}, End: textpos.Position{Line: 2}}, NewText: "echo 1;\r"}
	if len(edits) != 1 || edits[0] != want {
		t.Errorf("got %+v, want %+v", edits, want)
	}
}

func TestFormatEditsTurnAnyTextIntoAnyOther(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	pieces := []string{"a\n", "b\n", "c\n", "\n", "d", "\r\n", "e\r", "    f\n"}
	text := func() string {
		var b strings.Builder
		for n := r.Intn(12); n > 0; n-- {
			b.WriteString(pieces[r.Intn(len(pieces))])
		}
		return b.String()
	}
	for i := 0; i < 2000; i++ {
		source, formatted := text(), text()
		if got := applyEdits(t, source, FormatEdits(source, formatted)); got != formatted {
			t.Fatalf("FormatEdits(%q, %q) gives %q", source, formatted, got)
		}
	}
}

func TestFormatEditsPastTheDiffLimitReplaceTheChangedRegion(t *testing.T) {
	var a, b strings.Builder
	for i := 0; i < maxDiffSteps; i++ {
		a.WriteString("a\n")
		b.WriteString("b\n")
	}
	source, formatted := "<?php\n"+a.String()+"end\n", "<?php\n"+b.String()+"end\n"
	edits := FormatEdits(source, formatted)
	if len(edits) != 1 || edits[0].Range.Start.Line != 1 || edits[0].Range.End.Line != maxDiffSteps+1 {
		t.Fatalf("got %d edits, want the changed lines replaced in one", len(edits))
	}
	if got := applyEdits(t, source, edits); got != formatted {
		t.Error("the one edit gives the formatted text")
	}
}
