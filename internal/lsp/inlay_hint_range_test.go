package lsp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func inlayHintsIn(t *testing.T, h *lspHarness, uri string, startLine, startCol, endLine, endCol int) []protocol.InlayHint {
	t.Helper()
	resp := h.readResponse(h.send("textDocument/inlayHint", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
		"range": map[string]interface{}{
			"start": map[string]int{"line": startLine, "character": startCol},
			"end":   map[string]int{"line": endLine, "character": endCol},
		},
	}))
	raw, _ := json.Marshal(resp["result"])
	var hints []protocol.InlayHint
	if err := json.Unmarshal(raw, &hints); err != nil || hints == nil {
		t.Fatalf("inlay hints in %d:%d-%d:%d: %s", startLine, startCol, endLine, endCol, responseText(resp))
	}
	return hints
}

func inlayHintLabels(hints []protocol.InlayHint) string {
	var out []string
	for _, h := range hints {
		out = append(out, fmt.Sprintf("%d:%d %s", h.Position.Line, h.Position.Character, strings.Trim(h.Label, ": ")))
	}
	return strings.Join(out, ", ")
}

func TestInlayHintsStayInTheRequestedColumns(t *testing.T) {
	t.Parallel()
	const line = "$s = '😀'; str_repeat('b', 3);"
	for enc, wide := range map[string]int{"utf-16": 2, "utf-8": 4} {
		t.Run(enc, func(t *testing.T) {
			c := newPositionsCase(t, []string{enc})
			const uri = "file:///range/hints.php"
			c.h.notify("textDocument/didOpen", map[string]interface{}{
				"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": "<?php\n" + line + "\n" + line + "\n"},
			})
			// The bytes of the emoji become the client's columns for it.
			first := strings.Index(line, "'b'") - 4 + wide
			second := strings.Index(line, "3)") - 4 + wide
			one, two := fmt.Sprintf("1:%d string", first), fmt.Sprintf("1:%d times", second)
			for _, r := range []struct {
				name                                 string
				startLine, startCol, endLine, endCol int
				want                                 string
			}{
				{"before the hints", 1, 0, 1, 1, ""},
				{"up to the first", 1, 0, 1, first, ""},
				{"just past the first", 1, 0, 1, first + 1, one},
				{"from the first to the second", 1, first, 1, second, one},
				{"after the first", 1, first + 1, 1, second + 1, two},
				{"to column zero of the next line", 1, first, 2, 0, one + ", " + two},
				{"past the end of the line", 1, second, 1, 1000, two},
				{"no columns", 1, first, 1, first, ""},
			} {
				if got := inlayHintLabels(inlayHintsIn(t, c.h, uri, r.startLine, r.startCol, r.endLine, r.endCol)); got != r.want {
					t.Errorf("%s: got %q, want %q", r.name, got, r.want)
				}
			}
		})
	}
}

func TestBladeInlayHintsInARangeAreTheWholeViewsHintsThere(t *testing.T) {
	t.Parallel()
	view := `<p>Größe 😀</p>
@use('App\Models\User')
<p>😀 {{ (new User())->fullName(' - ', true) }} 😀 {{ (new User())->fullName(' + ', false) }}</p>
@php
    $copy = $user;
    $made = new User();
    $made->fullName(
        '😀',
        true
    );
@endphp
@if($made->fullName('a', true))
    <b>{{ $made->fullName('b', true) }}</b>
@endif
`
	h, _, viewURI := bladeWorkspace(t, view)
	defer h.close()

	lines := strings.Count(view, "\n")
	whole := inlayHintsIn(t, h, viewURI, 0, 0, lines, 0)
	if labels := inlayHintLabels(whole); strings.Count(labels, "separator") != 5 || !strings.Contains(labels, "5:9 User") {
		t.Fatalf("unexpected hints in the view: %s", labels)
	}
	compare := func(a, b protocol.Position) int {
		return (a.Line-b.Line)*1000 + a.Character - b.Character
	}
	marks := []protocol.Position{{}, {Line: 2}, {Line: 3}, {Line: 11, Character: 500}, {Line: lines}}
	for _, hint := range whole {
		marks = append(marks, hint.Position, protocol.Position{Line: hint.Position.Line, Character: hint.Position.Character + 1})
	}
	for _, start := range marks {
		for _, end := range marks {
			want := slices.DeleteFunc(slices.Clone(whole), func(hint protocol.InlayHint) bool {
				return compare(hint.Position, start) < 0 || compare(hint.Position, end) >= 0
			})
			got := inlayHintsIn(t, h, viewURI, start.Line, start.Character, end.Line, end.Character)
			if inlayHintLabels(got) != inlayHintLabels(want) {
				t.Fatalf("%+v to %+v:\n got %s\nwant %s", start, end, inlayHintLabels(got), inlayHintLabels(want))
			}
		}
	}
}
