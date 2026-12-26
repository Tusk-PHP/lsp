package resolve

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// A variable set to null is null, not of an unknown type; and a property's
// name where it's declared is no variable.
func TestNullVariableAndDeclaredProperty(t *testing.T) {
	const src = `<?php
namespace App;
class Box {
    private Box|Bag|null $held;
    private $untyped;
}
class Bag {}
$nothing = null;
echo $nothing;
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", src)
	r, file, lines := NewResolver(idx), parser.ParseFile(src, token.Latest), SplitLines(src)
	for _, c := range []struct {
		line, character int
		name, want      string
	}{
		{3, 27, "$held", ""},
		{4, 14, "$untyped", ""},
		{8, 7, "$nothing", "null"},
	} {
		if got := r.ResolveVariableTypeTyped(c.name, lines, textpos.Position{Line: c.line, Character: c.character}, file).FullString(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
