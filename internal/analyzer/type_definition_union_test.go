package analyzer

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Go to type definition on a value of several types goes to the first class
// of them that is declared somewhere.
func TestTypeDefinitionOfAUnionIsItsFirstClass(t *testing.T) {
	const uri = "file:///a.php"
	const source = `<?php
namespace App;
class Box {}
class Bag {}
interface Full {}
class Uses {
    private Bag|Box $held;
    function f(Box|\Throwable $a, \Throwable|Box $b, Bag|array $c, Box|Bag $d, int|string $e, Full&Box $g, ?Bag $h) {
        return [[$a], [$b], [$c], [$d], [$e], [$g], [$h], $this->held];
    }
}
`
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile(uri, source)
	a := NewAnalyzer(idx, nil)
	for needle, want := range map[string]string{
		"$a]": "a.php:2:6", "$b]": "a.php:2:6", "$c]": "a.php:3:6", "$d]": "a.php:2:6",
		"$e]": "", "$g]": "a.php:4:10", "$h]": "a.php:3:6", "held]": "a.php:3:6",
	} {
		got := ""
		if locs := a.FindTypeDefinition(uri, source, positionOf(t, source, needle)); len(locs) == 1 {
			got = places(locs[0].URI, locs[0].Range)[0]
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", needle, got, want)
		}
	}
}
