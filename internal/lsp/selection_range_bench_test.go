package lsp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func BenchmarkSelectionRange(b *testing.B) {
	for _, bc := range []struct {
		name   string
		source string
	}{
		{"ascii", benchmarkSource(false)},
		{"non-ascii", benchmarkSource(true)},
	} {
		b.Run(bc.name, func(b *testing.B) {
			s, uri := benchmarkServer(b, bc.source)
			raw, _ := json.Marshal(map[string]interface{}{
				"textDocument": map[string]interface{}{"uri": uri},
				"positions":    []interface{}{map[string]interface{}{"line": 1000, "character": 40}},
			})
			id := json.RawMessage("2")
			msg := &jsonRPCMessage{JSONRPC: "2.0", ID: &id, Method: "textDocument/selectionRange", Params: raw}
			b.ReportAllocs()
			for b.Loop() {
				s.handleMessage(msg)
			}
		})
	}
}

func BenchmarkSelectionDelimiters(b *testing.B) {
	for _, tc := range []struct{ name, close string }{{"balanced", ")"}, {"mismatched", "]"}} {
		for _, n := range []int{1000, 8000} {
			src := "<?php " + strings.Repeat("(", n) + strings.Repeat(tc.close, n)
			toks := lexer.Lex(src, token.Latest)
			// Keep the cursor outside the nesting to isolate delimiter matching.
			cursors := selectionCursors{offsets: []uint32{1}, spans: make([][]ast.Span, 1)}
			b.Run(fmt.Sprintf("%s/%d", tc.name, n), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					attachLexicalSpans(src, toks, cursors)
				}
			})
		}
	}
}
