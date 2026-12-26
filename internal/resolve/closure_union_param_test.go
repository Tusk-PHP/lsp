package resolve

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// A closure's parameter declared with several types has each of them, with its
// name resolved, as a function's has.
func TestClosureParameterOfSeveralTypes(t *testing.T) {
	const src = `<?php
namespace App;
use Lib\Bag;
class Box { function open() {} }
interface Full {}
$union = fn (Box|Bag|null $a) => $a;
$both = function (Box&Full $b) { return $b; };
$narrowed = function (Box|Bag|string $c) { if ($c instanceof Bag) { return $c; } return $c; };
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///bag.php", "<?php\nnamespace Lib;\nclass Bag { function fill() {} }\n")
	idx.IndexFile("file:///a.php", src)
	r, file, lines := NewResolver(idx), parser.ParseFile(src, token.Latest), SplitLines(src)
	typeAt := func(line int, needle string) ResolvedType {
		at := strings.LastIndex(lines[line], needle)
		return r.ResolveVariableTypeTyped(needle[strings.Index(needle, "$"):strings.Index(needle, "$")+2], lines, textpos.Position{Line: line, Character: at + strings.Index(needle, "$") + 1}, file)
	}
	for _, c := range []struct {
		line         int
		needle, want string
	}{
		{5, "=> $a", `App\Box|Lib\Bag|null`},
		{6, "return $b", `App\Box&App\Full`},
		{7, "{ return $c", `Lib\Bag`},
		{7, "} return $c", `App\Box|string`},
	} {
		if got := typeAt(c.line, c.needle).FullString(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.needle, got, c.want)
		}
	}
	for name, want := range map[string]string{"open": `App\Box::open`, "fill": `Lib\Bag::fill`} {
		if m := r.AccessedMemberOn(typeAt(5, "=> $a"), name, CallAccess); m == nil || m.FQN != want {
			t.Errorf("%s() on the union is %+v, want %s", name, m, want)
		}
	}
}
