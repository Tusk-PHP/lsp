package checks

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// What a closure outside any class is bound to may have more members than the
// class a docblock names; inside a class, `$this` is that class.
func TestUnknownMemberOnTheThisOfABoundClosure(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///classes.php", "<?php\nclass TestCase {}\nclass Response {}\n")
	src := `<?php
it('x', function () {
    $this->user = 1;
    $this->plugged();
    $response->gone();
});
class Suite {
    function run() {
        return function () { $this->missing(); };
    }
}
`
	rule := &UnknownMemberRule{TypeResolver: func(_ *parser.FileNode, e ast.Expr) resolve.ResolvedType {
		if e.Bounds().Text(src) == "$response" {
			return resolve.ParseGenericType("Response")
		}
		return resolve.ParseGenericType("TestCase")
	}}
	var lines []int
	for _, f := range rule.Check(parser.ParseFile(src, token.Latest), src, idx) {
		lines = append(lines, f.StartLine+1)
	}
	if len(lines) != 2 || lines[0] != 5 || lines[1] != 9 {
		t.Errorf("unknown members on lines %v, want 5 and 9", lines)
	}
}
