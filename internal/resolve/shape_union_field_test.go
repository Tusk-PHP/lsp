package resolve

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// A field of a shape shows every type it may have, not the most useful one.
func TestShapeFieldOfSeveralTypesShowsThemAll(t *testing.T) {
	const src = `<?php
namespace App;
class Box {}
/** @param array{id: string|Box, n?: int|null, at: Box&\Countable, list: array<int, Box|string>} $x */
function f($x) { return $x; }
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", src)
	rt := NewResolver(idx).ResolveVariableTypeTyped("$x", SplitLines(src), textpos.Position{Line: 4, Character: 25}, parser.ParseFile(src, token.Latest))
	if want := `array{id: string|App\Box, n?: ?int, at: App\Box&Countable, list: array<int, App\Box|string>}`; rt.FullString() != want {
		t.Errorf("got %s, want %s", rt.FullString(), want)
	}
}
