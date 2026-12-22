package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/document"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// semanticTokensSample is a file with every kind of token, several classes
// and literals that span lines, repeated so ranges land in its middle and
// far enough from its end that only a prefix of it is lexed.
func semanticTokensSample() string {
	var b strings.Builder
	b.WriteString("<?php\nnamespace App\\Models;\n\n")
	for i := range 24 {
		name := string(rune('A'+i)) + "Model"
		b.WriteString(`/**
 * A doc comment over
 * several lines.
 */
#[Attr\Entity]
final class ` + name + ` extends Base implements Shape
{
    private static int $count = 0x1F;
    public function __construct(private readonly string $név, int $plain) {}
    public static function make(int $a, string ...$rest): static
    {
        $text = <<<TXT
        héllo {$a}
        TXT;
        return new static("ünïcode", 1.5e3);
    }
}
enum
` + name + `Suit { case Hearts; }
$s = "a $b
  c {$d->e}
  f";
$h = <<<EOT
  x $y
  EOT;
/* block
   comment */ $after = (int)
   $before;
function ` + strings.ToLower(name) + `(int $first) { return fn() => $first; }

`)
	}
	return b.String()
}

type absToken struct{ line, char, length, typ, mods uint32 }

func absoluteTokens(data []uint32) []absToken {
	out := make([]absToken, 0, len(data)/5)
	var line, char uint32
	for i := 0; i+4 < len(data); i += 5 {
		if data[i] > 0 {
			line += data[i]
			char = 0
		}
		char += data[i+1]
		out = append(out, absToken{line, char, data[i+2], data[i+3], data[i+4]})
	}
	return out
}

func TestSemanticTokensRangeMatchesTheFullResultInTheRange(t *testing.T) {
	t.Parallel()
	source := semanticTokensSample()
	for first := 0; first < len(ast.NewLines(source)); first++ {
		for _, height := range []int{1, 4, 11} {
			checkRangeMatchesFull(t, source, first, first+height)
		}
	}
}

// A file longer than the lexing lookahead past the range: the range is lexed
// only up to a line after the lookahead, unless a comment or string still
// open there makes it lex the whole file.
func TestSemanticTokensRangeInALongFile(t *testing.T) {
	t.Parallel()
	filler := strings.Repeat("$a = 'x'; // filler line of code\n", 200)
	for name, source := range map[string]string{
		"code after the lookahead":            "<?php\nfunction top() {}\n" + filler + "class Bottom {}\n",
		"a comment open across the lookahead": "<?php\nfunction top() {}\n/*\n" + filler + "*/\nclass Bottom {}\n",
		"the lookahead reaches the last line": "<?php\nfunction top() {}\n" + filler[:len(filler)/2] + "class Bottom {}",
	} {
		t.Run(name, func(t *testing.T) {
			checkRangeMatchesFull(t, source, 0, 3)
			checkRangeMatchesFull(t, source, 1, 2)
		})
	}
}

// checkRangeMatchesFull checks that the range from line first to line last
// gets the tokens of the whole file's result that overlap it, in both encodings.
func checkRangeMatchesFull(t *testing.T, source string, first, last int) {
	t.Helper()
	tree := parser.ParseTree(source, token.Latest)
	lines := ast.NewLines(source)
	for _, enc := range []document.Encoding{document.UTF8, document.UTF16} {
		cols := document.NewColumns(source, enc)
		full := absoluteTokens(buildSemanticTokens(source, tree, cols))
		r := protocol.Range{Start: protocol.Position{Line: first}, End: protocol.Position{Line: last}}
		span := ast.Span{Start: clientOffset(source, lines, cols, r.Start), End: clientOffset(source, lines, cols, r.End)}
		got := absoluteTokens(buildSemanticTokensIn(source, lines, tree, cols, span))
		var want []absToken
		for _, tok := range full {
			// Tokens that overlap the range, a doc comment that starts above it included.
			start := lines[tok.line] + uint32(cols.FromClient(int(tok.line), int(tok.char)))
			end := lines[tok.line] + uint32(cols.FromClient(int(tok.line), int(tok.char+tok.length)))
			if start < span.End && end > span.Start {
				want = append(want, tok)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%v lines %d-%d:\n got %v\nwant %v", enc, first, last, got, want)
		}
	}
}

func openSemanticDoc(t *testing.T, h *lspHarness, uri, source string) {
	t.Helper()
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": source},
	})
}

func semanticRequest(t *testing.T, h *lspHarness, method string, params map[string]interface{}) map[string]json.RawMessage {
	t.Helper()
	resp := h.readResponse(h.send(method, params))
	if resp["error"] != nil {
		t.Fatalf("%s returned error: %v", method, resp["error"])
	}
	raw, _ := json.Marshal(resp["result"])
	var result map[string]json.RawMessage
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("%s: result %s: %v", method, raw, err)
	}
	return result
}

func TestSemanticTokensRangeAndDeltaRejectInvalidParams(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	defer h.close()
	h.readResponse(h.send("initialize", initParams()))
	for _, method := range []string{"textDocument/semanticTokens/range", "textDocument/semanticTokens/full/delta"} {
		resp := h.readResponse(h.send(method, "not an object"))
		if errObj, _ := resp["error"].(map[string]interface{}); errObj == nil || errObj["code"] != float64(-32602) {
			t.Errorf("%s with invalid params: %v", method, resp)
		}
	}
}

func TestHandleSemanticTokensRange(t *testing.T) {
	t.Parallel()
	h := initHarness(t)
	defer h.close()
	uri := "file:///tmp/semantic_range.php"
	source := "<?php\n$a = 1;\n\nfunction é($b) { return 'x'; }\n$c = 2;\n"
	openSemanticDoc(t, h, uri, source)

	result := semanticRequest(t, h, "textDocument/semanticTokens/range", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
		"range":        map[string]interface{}{"start": map[string]int{"line": 3, "character": 0}, "end": map[string]int{"line": 4, "character": 0}},
	})
	var data []uint32
	if err := json.Unmarshal(result["data"], &data); err != nil {
		t.Fatal(err)
	}
	got := absoluteTokens(data)
	if len(got) == 0 {
		t.Fatal("no tokens in the range")
	}
	// The first token is encoded from the start of the file, as in a full result.
	if data[0] != 3 || data[1] != 0 {
		t.Errorf("first token at delta %d:%d, want 3:0 (function on line 3)", data[0], data[1])
	}
	for _, tok := range got {
		if tok.line != 3 {
			t.Errorf("token outside the range: %+v", tok)
		}
	}
	if _, ok := result["resultId"]; ok {
		t.Error("a range result carries no resultId")
	}
}

func TestHandleSemanticTokensDelta(t *testing.T) {
	t.Parallel()
	h := initHarness(t)
	defer h.close()
	uri := "file:///tmp/semantic_delta.php"
	source := semanticTokensSample()
	openSemanticDoc(t, h, uri, source)
	textDoc := map[string]interface{}{"uri": uri}

	full := semanticRequest(t, h, "textDocument/semanticTokens/full", map[string]interface{}{"textDocument": textDoc})
	var firstID string
	if err := json.Unmarshal(full["resultId"], &firstID); err != nil || firstID == "" {
		t.Fatalf("full result has no resultId: %s", full["resultId"])
	}
	var before []uint32
	json.Unmarshal(full["data"], &before)

	// One line edit: a variable renamed in the third class.
	line := strings.Count(source[:strings.Index(source, "class CModel")], "\n") + 2
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri, "version": 2},
		"contentChanges": []map[string]interface{}{{
			"range": map[string]interface{}{"start": map[string]int{"line": line, "character": 4}, "end": map[string]int{"line": line, "character": 4}},
			"text":  "// a new comment\n    ",
		}},
	})

	delta := semanticRequest(t, h, "textDocument/semanticTokens/full/delta", map[string]interface{}{"textDocument": textDoc, "previousResultId": firstID})
	var edits []protocol.SemanticTokensEdit
	if err := json.Unmarshal(delta["edits"], &edits); err != nil {
		t.Fatalf("delta result has no edits: %v", delta)
	}
	var secondID string
	json.Unmarshal(delta["resultId"], &secondID)
	if secondID == "" || secondID == firstID {
		t.Errorf("delta resultId %q, want a new one (previous %q)", secondID, firstID)
	}
	if len(edits) != 1 || len(edits[0].Data) > 15 || edits[0].DeleteCount > 15 {
		t.Fatalf("one added comment gave edits %+v, want one small edit", edits)
	}
	after := slices.Concat(before[:edits[0].Start], edits[0].Data, before[edits[0].Start+edits[0].DeleteCount:])
	current := buildSemanticTokens(h.server.getDocument(uri), parser.ParseTree(h.server.getDocument(uri), token.Latest), document.NewColumns(h.server.getDocument(uri), h.server.encoding))
	if !slices.Equal(after, current) {
		t.Error("the edits applied to the previous data are not the current tokens")
	}

	// An unknown or stale previous id gets the whole result.
	for _, previous := range []string{"no-such-id", firstID} {
		stale := semanticRequest(t, h, "textDocument/semanticTokens/full/delta", map[string]interface{}{"textDocument": textDoc, "previousResultId": previous})
		if _, ok := stale["data"]; !ok {
			t.Errorf("previousResultId %q: want a full result, got %v", previous, stale)
		}
	}

	// didClose drops the kept result.
	h.notify("textDocument/didClose", map[string]interface{}{"textDocument": textDoc})
	h.readResponse(h.send("textDocument/semanticTokens/range", map[string]interface{}{"textDocument": textDoc, "range": map[string]interface{}{"start": map[string]int{}, "end": map[string]int{}}}))
	h.server.semanticResults.mu.Lock()
	kept := len(h.server.semanticResults.last)
	h.server.semanticResults.mu.Unlock()
	if kept != 0 {
		t.Errorf("%d results kept after didClose, want none", kept)
	}
}

func TestSemanticTokensEditsTurnThePreviousDataIntoTheCurrent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ previous, current []uint32 }{
		{nil, nil},
		{[]uint32{1, 2, 3}, []uint32{1, 2, 3}},
		{nil, []uint32{1, 2}},
		{[]uint32{1, 2}, nil},
		{[]uint32{1, 2, 3, 4}, []uint32{1, 9, 4}},
		{[]uint32{1, 1, 1}, []uint32{1, 1, 1, 1}},
		{[]uint32{5, 1, 2}, []uint32{1, 2}},
	} {
		edits := semanticTokensEdits(tc.previous, tc.current)
		got := slices.Clone(tc.previous)
		for _, e := range edits {
			got = slices.Concat(got[:e.Start], e.Data, got[e.Start+e.DeleteCount:])
		}
		if !slices.Equal(got, tc.current) && len(got)+len(tc.current) > 0 {
			t.Errorf("%v -> %v: edits %+v give %v", tc.previous, tc.current, edits, got)
		}
		if slices.Equal(tc.previous, tc.current) && len(edits) != 0 {
			t.Errorf("%v unchanged: edits %+v, want none", tc.previous, edits)
		}
	}
}

func awaitTokensRefresh(t *testing.T, refreshSupport bool) bool {
	t.Helper()
	h := initHarnessWithCaps(t, map[string]interface{}{
		"workspace": map[string]interface{}{"semanticTokens": map[string]interface{}{"refreshSupport": refreshSupport}},
	})
	defer h.close()
	h.await("indexing", h.server.mainFolder().settled)
	// Everything sent before the response to this request was sent before it.
	sync := h.send("workspace/symbol", map[string]interface{}{"query": "x"})
	deadline := time.After(5 * time.Second)
	refreshed := false
	for {
		select {
		case msg := <-h.responses:
			if msg["method"] == "workspace/semanticTokens/refresh" {
				if _, ok := msg["id"]; !ok {
					t.Error("refresh sent without an id")
				}
				refreshed = true
			}
			if id, _ := msg["id"].(float64); int(id) == sync && msg["method"] == nil {
				return refreshed
			}
		case <-deadline:
			t.Fatal("no response to workspace/symbol")
		}
	}
}

func TestSemanticTokensRefreshAfterIndexingOnlyWhenTheClientSupportsIt(t *testing.T) {
	t.Parallel()
	if !awaitTokensRefresh(t, true) {
		t.Error("no workspace/semanticTokens/refresh after indexing for a client with refreshSupport")
	}
	if awaitTokensRefresh(t, false) {
		t.Error("workspace/semanticTokens/refresh sent to a client without refreshSupport")
	}
}

func largeVendorSource(b *testing.B) string {
	path := filepath.Join(testdataPath(), "..", "laravel", "vendor", "laravel", "framework", "src", "Illuminate", "Database", "Query", "Builder.php")
	content, err := os.ReadFile(path)
	if err != nil {
		b.Skipf("testdata/laravel/vendor is missing (run `composer install --working-dir testdata/laravel`): %v", err)
	}
	return string(content)
}

func BenchmarkSemanticTokens(b *testing.B) {
	source := largeVendorSource(b)
	tree := parser.ParseTree(source, token.Latest)
	lines := ast.NewLines(source)
	b.Run("full", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			buildSemanticTokens(source, tree, document.NewColumns(source, document.UTF16))
		}
	})
	// One screen of 60 lines, at the top of the file and in its middle.
	for name, first := range map[string]int{"range-top": 0, "range-middle": len(lines) / 2} {
		b.Run(name, func(b *testing.B) {
			span := ast.Span{Start: lines[first], End: lines[first+60]}
			b.ReportAllocs()
			for b.Loop() {
				buildSemanticTokensIn(source, ast.NewLines(source), tree, document.NewColumns(source, document.UTF16), span)
			}
		})
	}
	b.Run("delta", func(b *testing.B) {
		previous := buildSemanticTokens(source, tree, document.NewColumns(source, document.UTF16))
		at := lines[len(lines)/2]
		edited := source[:at] + "        $edited = 1;\n" + source[at:]
		editedTree := parser.ParseTree(edited, token.Latest)
		b.ReportAllocs()
		sent := 0
		for b.Loop() {
			current := buildSemanticTokens(edited, editedTree, document.NewColumns(edited, document.UTF16))
			sent = len(semanticTokensEdits(previous, current)[0].Data)
		}
		b.ReportMetric(float64(sent), "sent-numbers")
		b.ReportMetric(float64(len(previous)), "full-numbers")
	})
}
