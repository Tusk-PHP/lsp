package resolve

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Engine.GlobalType types a variable a `global` statement brings in, until
// another write reaches the read, and only a global the hook knows.
func TestGlobalTypeTypesGlobalStatements(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///db.php", "<?php\nclass DB {}\nclass Other {}\n")
	hook := func(name string) string {
		if name == "$db" {
			return `\DB`
		}
		return ""
	}
	typeAt := func(e *Engine, src, marker string) string {
		t.Helper()
		lines := SplitLines(src)
		file := parser.ParseFile(src, token.Latest)
		for i, l := range lines {
			if c := strings.Index(l, marker); c >= 0 {
				return e.Resolver().ResolveVariableTypeTyped("$db", lines, textpos.Position{Line: i, Character: c + 1}, file).FullString()
			}
		}
		t.Fatalf("no %q in the source", marker)
		return ""
	}
	withHook := NewEngine(idx)
	withHook.GlobalType = hook

	cases := []struct {
		name, src string
		engine    *Engine
		want      string
	}{
		{"global statement", "<?php\nnamespace App;\nfunction f() {\n    global $db;\n    $db->read;\n}\n", withHook, "DB"},
		{"assigned after", "<?php\nfunction f() {\n    global $db;\n    $db = new Other();\n    $db->read;\n}\n", withHook, "Other"},
		{"no global statement", "<?php\nfunction f($x) {\n    $db->read;\n}\n", withHook, ""},
		{"an untyped parameter by that name", "<?php\nfunction f($db) {\n    $db->read;\n}\n", withHook, ""},
		{"a global the hook doesn't know", "<?php\nfunction f() {\n    global $db2, $db;\n    $db->read;\n}\n", NewEngine(idx), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := typeAt(tc.engine, tc.src, "$db->read"); got != tc.want {
				t.Errorf("$db = %q, want %q", got, tc.want)
			}
		})
	}

	unknown := NewEngine(idx)
	unknown.GlobalType = func(string) string { return "" }
	if got := typeAt(unknown, "<?php\nfunction f() {\n    global $db;\n    $db->read;\n}\n", "$db->read"); got != "" {
		t.Errorf("a global the hook gives no type: $db = %q", got)
	}
}
