package resolve

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// Engine.ClosureThis binds `$this` in the closures passed to a call, and in
// those inside them, over what the callee's docblock says.
func TestClosureThisHook(t *testing.T) {
	const src = `<?php
/** @param-closure-this Documented $c */
function it(string $d, $c) {}
/** @param-closure-this Documented $c */
function other($c) {}
it('a', function () {
    echo $this; // direct
    $x = $this->next();
    echo $x; // from a variable
    foo(function () { echo $this; // nested
    });
    $f = function () { echo $this; // nested, not an argument
    };
    foo(static function () { echo $this; // nested static
    });
    $g = static fn () => [$this, // static, not an argument
    ];
    function named() { echo $this; // in a function
    }
    new class { function m() { echo $this; // in a class
    } };
});
it('b', fn () => foo($this, // arrow
));
it('c', static function () { echo $this; // static
});
unknown_it('d', function () { echo $this; // callee not indexed
});
other(function () { echo $this; // documented
});
echo $this; // outside
`
	const uri = "file:///a.php"
	idx := symbols.NewIndex()
	idx.IndexFile("file:///classes.php", "<?php\nclass Bound { public function next(): Other {} }\nclass Other {}\nclass Documented {}\n")
	idx.IndexFile(uri, src)
	e := NewEngine(idx)
	e.ClosureThis = func(_ *Resolver, site ClosureThisSite) ResolvedType {
		call, ok := site.Call.(*ast.Call)
		if !ok || site.URI != uri || site.Source != src || site.File == nil {
			t.Errorf("asked about %+v", site)
			return ResolvedType{}
		}
		name := call.Callee.Bounds().Text(src)
		if (site.Callee != nil) != (name == "it" || name == "other") {
			t.Errorf("%s: callee %v", name, site.Callee)
		}
		if strings.HasSuffix(name, "it") {
			return ResolvedType{FQN: "Bound"}
		}
		return ResolvedType{}
	}
	file := parser.ParseFile(src, token.Latest)
	lines := SplitLines(src)
	at := func(r *Resolver, marker string) string {
		for i, l := range lines {
			if strings.HasSuffix(l, "// "+marker) {
				name := "$this"
				if strings.Contains(l, "$x") {
					name = "$x"
				}
				return r.ResolveVariableTypeTyped(name, lines, textpos.Position{Line: i, Character: strings.LastIndex(l, name) + 1}, file).FullString()
			}
		}
		t.Fatalf("no line marked %q", marker)
		return ""
	}
	for _, c := range []struct{ marker, known, unknown string }{
		{"direct", "Bound", "Documented"},
		{"from a variable", "Other", ""},
		{"nested", "Bound", "Documented"},
		{"nested, not an argument", "Bound", "Documented"},
		{"nested static", "", ""},
		{"static, not an argument", "", ""},
		{"in a function", "", ""},
		{"arrow", "Bound", "Documented"},
		{"static", "", ""},
		{"callee not indexed", "Bound", ""},
		{"documented", "Documented", "Documented"},
		{"outside", "", ""},
	} {
		// The answers are remembered: each kind of request has its own.
		if got := at(e.ResolverFor(uri, src), c.marker); got != c.known {
			t.Errorf("%s: %q, want %q", c.marker, got, c.known)
		}
		if got := at(e.Resolver(), c.marker); got != c.unknown {
			t.Errorf("%s, on a request that doesn't know the file: %q, want %q", c.marker, got, c.unknown)
		}
		if got := at(e.ResolverFor(uri, "<?php\n"), c.marker); got != c.unknown {
			t.Errorf("%s, on a request about another file: %q, want %q", c.marker, got, c.unknown)
		}
	}
	if got := at(e.ResolverFor(uri, src), "in a class"); got == "Bound" {
		t.Errorf("in a class: %q", got)
	}
}
