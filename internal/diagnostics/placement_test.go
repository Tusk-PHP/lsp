package diagnostics

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

const savedText = "<?php\n$a = 1;\n$b = 2;\n$c = [\n    3,\n];\n$d = 4;\n"

func finding(code string, startLine, endLine, endCol int) Diagnostic {
	return Diagnostic{Code: code, Range: textpos.Range{Start: textpos.Position{Line: startLine, Character: 1}, End: textpos.Position{Line: endLine, Character: endCol}}}
}

func savedDiagnostics() []Diagnostic {
	return []Diagnostic{
		finding("a", 1, 1, 2),
		finding("b", 2, 2, 2),
		finding("c", 3, 5, 1),
		finding("d", 6, 7, 0),
		{Code: "file", wholeFile: true},
	}
}

func places(diags []Diagnostic) string {
	var out []string
	for _, d := range diags {
		out = append(out, fmt.Sprintf("%s:%d-%d", d.Code, d.Range.Start.Line, d.Range.End.Line))
	}
	return strings.Join(out, " ")
}

func TestPlaceInMovesFindingsWithTheirLinesAndDropsThoseOfChangedLines(t *testing.T) {
	all := "a:1-1 b:2-2 c:3-5 d:6-7 file:0-0"
	for _, tc := range []struct{ name, text, want string }{
		{"the same text", savedText, all},
		{"other line breaks", strings.ReplaceAll(savedText, "\n", "\r\n"), all},
		{"a byte order mark the editor leaves out", "\ufeff" + savedText, all},
		{"a line typed above", strings.Replace(savedText, "$a", "// new\n$a", 1), "a:2-2 b:3-3 c:4-6 d:7-8"},
		{"a line deleted", strings.Replace(savedText, "$b = 2;\n", "", 1), "a:1-1 c:2-4 d:5-6"},
		{"a line edited", strings.Replace(savedText, "$b = 2;", "$b = 22;", 1), "a:1-1 c:3-5 d:6-7"},
		{"a line typed inside a finding", strings.Replace(savedText, "    3,\n", "    3,\n    5,\n", 1), "a:1-1 b:2-2 d:7-8"},
		{"a line typed right below a finding", strings.Replace(savedText, "];\n", "];\n// new\n", 1), "a:1-1 b:2-2 c:3-5 d:7-8"},
		{"two edits apart", strings.Replace(strings.Replace(savedText, "$a = 1;\n", "", 1), "$d", "// new\n$d", 1), "b:1-1 c:2-4 d:6-7"},
		{"everything deleted", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := places(placeIn(tc.text, savedText, savedDiagnostics())); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPlaceInLeavesTheKeptFindingsAlone(t *testing.T) {
	saved := savedDiagnostics()
	placeIn("<?php\n\n"+strings.TrimPrefix(savedText, "<?php\n"), savedText, saved)
	if got, want := places(saved), places(savedDiagnostics()); got != want {
		t.Errorf("undoing the edit needs the findings at their saved places, got %q, want %q", got, want)
	}
}

func TestPlaceInDropsAFindingOutsideItsOwnTextOnceTheTextChanged(t *testing.T) {
	if got := placeIn("<?php\n// new\n", "<?php\n", []Diagnostic{finding("gone", 9, 9, 2)}); len(got) != 0 {
		t.Errorf("a finding past the end of its text has no line to move with, got %q", places(got))
	}
}

func TestPlaceInMatchesAFileThatIsNotUTF8WithTheTextTheEditorDecoded(t *testing.T) {
	disk, editor := "<?php\n$a = 'caf\xe9';\n$b = 2;\n", "<?php\n$a = 'café';\n$b = 2;\n"
	found := []Diagnostic{finding("a", 1, 1, 2), finding("b", 2, 2, 2)}
	if got := places(placeIn(editor, disk, found)); got != "a:1-1 b:2-2" {
		t.Errorf("text the editor only decoded isn't an edit, got %q", got)
	}
	if got := places(placeIn(strings.Replace(editor, "$a", "$z", 1), disk, found)); got != "b:2-2" {
		t.Errorf("an edited line still loses its finding, got %q", got)
	}
}

func TestChangedLinesOfALongInsertionKeepTheLinesAroundIt(t *testing.T) {
	inserted := strings.Repeat("// new\n", maxDiffSteps+1)
	text := strings.Replace(savedText, "$b", inserted+"$b", 1)
	want := fmt.Sprintf("a:1-1 b:%d-%d", maxDiffSteps+3, maxDiffSteps+3)
	if got := places(placeIn(text, savedText, savedDiagnostics()[:2])); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// savedProvider keeps an on-save finding on `$user?->name` and a tool finding
// on `strlen(1)`, both worked out for the returned source.
func savedProvider(uri string) (*Provider, string) {
	source := "<?php\n$x = 1;\necho $x?->name;\nstrlen(1);\n"
	p := newTestProvider()
	native, tool := finding("redundant-nullsafe", 2, 2, 10), finding("argument.type", 3, 3, 9)
	native.Source, tool.Source = "tusk-php", "phpstan"
	p.saveResults[uri] = savedFindings{source: source, diags: []Diagnostic{native}}
	p.toolResults[uri] = toolFindings{source: source, diags: []Diagnostic{tool}}
	return p, source
}

func savedPlaces(p *Provider, uri, text string) string {
	return places(slices.DeleteFunc(p.Analyze(uri, text), func(d Diagnostic) bool {
		return d.Code != "redundant-nullsafe" && d.Code != "argument.type"
	}))
}

func TestAnalyzeReportsSavedFindingsOnlyWhereTheirCodeStillIs(t *testing.T) {
	uri := "file:///saved.php"
	p, source := savedProvider(uri)
	both := "argument.type:3-3 redundant-nullsafe:2-2"
	for _, step := range []struct{ name, text, want string }{
		{"as saved", source, both},
		{"the on-save rule's line deleted", strings.Replace(source, "echo $x?->name;\n", "", 1), "argument.type:2-2"},
		{"undone", source, both},
		{"the tool's line deleted", strings.Replace(source, "strlen(1);\n", "", 1), "redundant-nullsafe:2-2"},
		{"typed above", strings.Replace(source, "$x = 1;", "$x = 1;\n", 1), "argument.type:4-4 redundant-nullsafe:3-3"},
		{"undone again", source, both},
	} {
		if got := savedPlaces(p, uri, step.text); got != step.want {
			t.Errorf("%s: got %q, want %q", step.name, got, step.want)
		}
	}
	p.ClearCache(uri)
	if got := savedPlaces(p, uri, source); got != "" {
		t.Errorf("a closed file keeps no saved findings, got %q", got)
	}
}

func TestAnIgnoreCommentMovesWithTheSavedFindingItIsFor(t *testing.T) {
	uri := "file:///saved.php"
	p, source := savedProvider(uri)
	text := strings.Replace(source, "echo", "// @tusk-ignore redundant-nullsafe\necho", 1)
	if got := savedPlaces(p, uri, text); got != "argument.type:4-4" {
		t.Errorf("a comment typed after the save ignores the finding below it, got %q", got)
	}
}

func BenchmarkPlaceSavedFindings(b *testing.B) {
	source := benchmarkSource(400, false) // about 5,000 lines
	diags := []Diagnostic{finding("first", 9, 9, 4), finding("last", 4000, 4000, 4)}
	halves := func(old, new string) string {
		at := len(source) / 2
		return strings.Replace(source[:at], old, new, 1) + strings.Replace(source[at:], old, new, 1)
	}
	for _, tc := range []struct{ name, text string }{
		{"one-line", strings.Replace(source, "$sum = 0;", "$sum = 1;", 1)},
		{"two-places", halves("$sum = 0;", "$sum = 1;")},
		{"rewritten", strings.ReplaceAll(source, "$sum", "$total")},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				placeIn(tc.text, source, diags)
			}
		})
	}
}
