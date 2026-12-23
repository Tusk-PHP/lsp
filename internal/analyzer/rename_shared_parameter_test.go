package analyzer

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	shapeURI  = "file:///Shape.php"
	squareURI = "file:///Square.php"
	circleURI = "file:///Circle.php"
	growURI   = "file:///grow.php"
)

func shapeSources() map[string]string {
	return map[string]string{
		shapeURI: "<?php\nnamespace App;\ninterface Shape { public function scale(float $by, int $times = 1): void; }\n",
		squareURI: `<?php
namespace App;
class Square implements Shape
{
    public function scale(float $by, int $times = 1): void { echo $by; $this->scale(by: $by); }
}
final class Tile extends Square
{
    public function scale(float $by, int $times = 1): void { parent::scale(by: $by); }
}
`,
		circleURI: "<?php\nnamespace App;\nclass Circle implements Shape { public function scale(float $by, int $times = 1): void { $f = fn () => $by; } }\nclass Dot implements Shape { public function scale(float $amount, int $times = 1): void {} }\nclass Fish { public function scale(float $by): void {} }\n",
		growURI:   "<?php\nnamespace App;\nfunction grow(Shape $s, Square $q, Tile $t, Circle $c, Dot $d, Fish $f): void {\n    $s->scale(by: 2, times: 3);\n    $q->scale(by: 2);\n    $t->scale(by: 2);\n    $c->scale(by: 2);\n    $d->scale(amount: 2);\n    $f->scale(by: 2);\n}\n",
	}
}

// Whichever of the methods it starts from, the rename reaches them all, and
// the calls through any of them.
func TestRenamingAParameterRenamesItAcrossTheHierarchy(t *testing.T) {
	sources := shapeSources()
	rest := strings.NewReplacer("$by", "$factor", "by:", "factor:")
	want := map[string]string{
		shapeURI:  rest.Replace(sources[shapeURI]),
		squareURI: rest.Replace(sources[squareURI]),
		circleURI: strings.Replace(rest.Replace(sources[circleURI]), "class Fish { public function scale(float $factor)", "class Fish { public function scale(float $by)", 1),
		growURI:   strings.Replace(rest.Replace(sources[growURI]), "$f->scale(factor:", "$f->scale(by:", 1),
	}
	for _, from := range []struct{ uri, marker string }{
		{shapeURI, "$by"},
		{squareURI, "$by"},
		{squareURI, "$by); }\n}\n"},
		{circleURI, "$by"},
	} {
		got := renamed(t, sources, from.uri, from.marker, "$factor")
		for uri := range sources {
			if got[uri] != want[uri] {
				t.Errorf("from %s %q, %s:\n got %s\nwant %s", from.uri, from.marker, uri, got[uri], want[uri])
			}
		}
	}

	got := renamed(t, sources, circleURI, "$amount", "$factor")
	if len(got) != 2 || !strings.Contains(got[circleURI], "class Dot implements Shape { public function scale(float $factor") || !strings.Contains(got[growURI], "$d->scale(factor: 2)") || strings.Contains(got[growURI], "$s->scale(factor") {
		t.Errorf("a parameter with a name of its own is Dot's alone: %v", got)
	}
}

// The name has to be free in each of the methods.
func TestRenamingASharedParameterToANameAnotherMethodUses(t *testing.T) {
	sources := shapeSources()
	a, read := setupRenameAnalyzer(sources)
	edit, err := a.Rename(t.Context(), shapeURI, sources[shapeURI], positionOf(t, sources[shapeURI], "$by"), "$f", read)
	if edit != nil || err == nil || !strings.Contains(err.Error(), `App\Circle::scale()`) || !strings.Contains(err.Error(), "$f is already used") {
		t.Errorf("got %v, %v, want an error that names Circle", edit, err)
	}
}

// A method that can't be changed keeps the name for the others: only the one
// asked about is renamed, with the calls that name it.
func TestRenamingAParameterSharedWithAVendorsInterface(t *testing.T) {
	sources := shapeSources()
	a, read := setupRenameAnalyzer(sources)
	a.index.IndexFileWithSource(shapeURI, sources[shapeURI], symbols.SourceVendor)
	edit, err := a.Rename(t.Context(), circleURI, sources[circleURI], positionOf(t, sources[circleURI], "$by"), "$factor", read)
	if err != nil || edit == nil {
		t.Fatalf("got %v, %v, want edits", edit, err)
	}
	if len(edit.Changes) != 2 {
		t.Errorf("changed %v, want Circle.php and grow.php", edit.Changes)
	}
	if got := applyEdits(sources[growURI], edit.Changes[growURI]); got != strings.Replace(sources[growURI], "$c->scale(by:", "$c->scale(factor:", 1) {
		t.Errorf("calls:\n%s", got)
	}
}

// An open document's text is what is edited, and a method that is gone from it
// is left out.
func TestRenamingASharedParameterReadsOpenDocuments(t *testing.T) {
	sources := shapeSources()
	a, _ := setupRenameAnalyzer(sources)
	open := map[string]string{circleURI: "<?php\n"}
	edit, err := a.Rename(t.Context(), shapeURI, sources[shapeURI], positionOf(t, sources[shapeURI], "$by"), "$factor", func(uri string) string { return open[uri] })
	if err != nil || edit == nil {
		t.Fatalf("got %v, %v, want edits", edit, err)
	}
	if len(edit.Changes[circleURI]) != 0 || len(edit.Changes[squareURI]) == 0 {
		t.Errorf("changes = %v, want Square.php's and none in Circle.php", edit.Changes)
	}
}

// Traits, abstract and static methods share a parameter as well; constructors
// and private methods don't.
func TestWhatSharesAParameter(t *testing.T) {
	const uri = "file:///all.php"
	for _, c := range []struct{ name, src, want string }{
		{"abstract", "abstract class A { abstract function f(int $x); }\nclass B extends A { function f(int $x) {} }\nfunction g(A $a) { $a->f(x: 1); }", "abstract class A { abstract function f(int $y); }\nclass B extends A { function f(int $y) {} }\nfunction g(A $a) { $a->f(y: 1); }"},
		{"static", "class A { static function f(int $x) {} }\nclass B extends A { static function f(int $x) {} }\nA::f(x: 1); B::f(x: 1);", "class A { static function f(int $y) {} }\nclass B extends A { static function f(int $y) {} }\nA::f(y: 1); B::f(y: 1);"},
		{"trait", "trait T { function f(int $x) {} }\nclass B { use T; }\nclass C extends B { function f(int $x) {} }\nfunction g(B $b, C $c) { $b->f(x: 1); $c->f(x: 1); }", "trait T { function f(int $y) {} }\nclass B { use T; }\nclass C extends B { function f(int $y) {} }\nfunction g(B $b, C $c) { $b->f(y: 1); $c->f(y: 1); }"},
		{"constructor", "class A { function __construct(int $x) {} }\nclass B extends A { function __construct(int $x) {} }\nnew A(x: 1); new B(x: 1);", "class A { function __construct(int $y) {} }\nclass B extends A { function __construct(int $x) {} }\nnew A(y: 1); new B(x: 1);"},
		{"private", "class A { private function f(int $x) {} }\nclass B extends A { function f(int $x) {} }", "class A { private function f(int $y) {} }\nclass B extends A { function f(int $x) {} }"},
		{"variadic", "class A { function f(int $x) {} }\nclass B extends A { function f(int ...$x) {} }", "class A { function f(int $y) {} }\nclass B extends A { function f(int ...$x) {} }"},
	} {
		src := "<?php\n" + c.src
		if got := renamed(t, map[string]string{uri: src}, uri, "$x", "$y")[uri]; got != "<?php\n"+c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}
