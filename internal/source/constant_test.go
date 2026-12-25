package sourcectx

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// nameAtMark reads the name at the `|` of a snippet.
func nameAtMark(t *testing.T, marked string) *NameContext {
	t.Helper()
	before, after, ok := strings.Cut(marked, "|")
	if !ok {
		t.Fatalf("no | in %q", marked)
	}
	src := before + after
	return NewDocument("file:///use.php", src, phpparser.OnlyGrammar(token.Latest)).NameAt(positionOf(t, src+"\x00", after+"\x00"))
}

func constantResolver() *resolve.Resolver {
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///foo.php", "<?php\nnamespace Foo;\nconst BARX = 1;\nconst ONLY = 1;\nclass Box { const BARX = 2; }\n")
	idx.IndexFile("file:///global.php", "<?php\nconst TOP = 1;\nfunction BARX() {}\nclass Top {}\n")
	idx.IndexFile("file:///use.php", "<?php\nnamespace App;\nclass Own { const BARX = 3; const MINE = 4; }\n")
	return resolve.NewResolver(idx)
}

func fqnOf(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	return sym.FQN
}

func TestConstantIsTheConstantTheCursorIsOn(t *testing.T) {
	r := constantResolver()
	for marked, want := range map[string]string{
		"<?php\necho BA|RX;":                                            "",
		"<?php\nnamespace Foo;\necho BA|RX;":                            `Foo\BARX`,
		"<?php\nnamespace Foo;\necho 1;\nnamespace Other;\necho BA|RX;": "",
		"<?php\nnamespace Foo {\necho BA|RX;\n}\nnamespace {\n}":        `Foo\BARX`,
		"<?php\nnamespace Foo {\n}\nnamespace {\necho BA|RX;\n}":        "",
		"<?php\nnamespace App;\necho \\Foo\\BA|RX;":                     `Foo\BARX`,
		"<?php\nnamespace App;\necho T|OP . PHP_EOL;":                   "TOP",
		"<?php\nnamespace App;\necho TOP . PHP|_EOL;":                   "PHP_EOL",
		"<?php\nnamespace App;\nuse const Foo\\BA|RX;":                  `Foo\BARX`,
		"<?php\nnamespace App;\nuse const Foo\\{BA|RX, Z};":             `Foo\BARX`,
		"<?php\nnamespace App;\nuse const Foo\\BARX as M|INE;":          `Foo\BARX`,
		"<?php\nnamespace App;\nuse const Foo\\BARX as M;\necho |M;":    `Foo\BARX`,
		"<?php\nfunction f() { use const Foo\\BA|RX; }":                 `Foo\BARX`,
		"<?php\nnamespace Foo;\nconst BA|RX = 1;":                       `Foo\BARX`,
		"<?php\nnamespace App;\nconst T|OP = 1;":                        "",
		"<?php\nnamespace App;\nclass Own { function f() { BA|RX; } }":  "",
		"<?php\nnamespace App;\nclass Own { function f($a = T|OP) {} }": "TOP",
		"<?php\nnamespace App;\nclass Own { const A = T|OP; }":          "TOP",
		"<?php\nnamespace App;\n#[A(T|OP)]\nclass Own {}":               "TOP",
		"<?php\nnamespace App;\nenum E: int { case A = T|OP; }":         "TOP",
		"<?php\nnamespace App;\n$x = \"{$a[T|OP]}\";":                   "TOP",
		"<?php\nnamespace App;\nf(T|OP);":                               "TOP",
		"<?php\nnamespace App;\n$x = new class(T|OP) {};":               "TOP",
		"<?php\nnamespace App;\n$x = [T|OP => 1];":                      "TOP",
	} {
		sym, ok := nameAtMark(t, marked).Constant(r)
		if !ok {
			t.Errorf("%q: the cursor is on a constant", marked)
		}
		if got := fqnOf(sym); got != want {
			t.Errorf("%q: Constant = %q, want %q", marked, got, want)
		}
	}
}

func TestConstantIsNotSetOnOtherNames(t *testing.T) {
	r := constantResolver()
	for _, marked := range []string{
		"<?php\nnew T|OP();",
		"<?php\nnew T|OP;",
		"<?php\nT|OP();",
		"<?php\nT|OP::A;",
		"<?php\nT|OP::a();",
		"<?php\nT|OP::$a;",
		"<?php\n$a instanceof T|OP;",
		"<?php\nA::T|OP;",
		"<?php\nfunction f(T|OP $a) {}",
		"<?php\nf(T|OP: 1);",
		"<?php\nclass A extends T|OP {}",
		"<?php\nclass A { const T|OP = 1; }",
		"<?php\nuse T|OP;",
		"<?php\nuse function T|OP;",
		"<?php\nuse const Foo\\BARX a|s MINE;",
		"<?php\nuse Foo\\{co|nst BARX};",
		"<?php\n// T|OP",
		"<?php\n$x = 'T|OP';",
		"<?php\n$x = \"$a[T|OP]\";",
	} {
		if sym, ok := nameAtMark(t, marked).Constant(r); ok || sym != nil {
			t.Errorf("%q: Constant = %+v, %v, want none", marked, sym, ok)
		}
	}
}

func TestStandaloneSymbolGivesAConstantOnlyOutsideCode(t *testing.T) {
	r := constantResolver()
	for marked, want := range map[string]string{
		"<?php\nuse Vendor\\Foo;\n// see Foo\\B|ox":                      `Foo\Box`,
		"<?php\nnew T|op;":                                               "Top",
		"<?php\nnew T|OP;":                                               "Top",
		"<?php\nclass A extends PHP|_EOL {}":                             "",
		"<?php\nclass PHP|_EOL {}":                                       "",
		"<?php\nclass A implements PHP|_EOL {}":                          "",
		"<?php\ninterface A extends PHP|_EOL {}":                         "",
		"<?php\ninterface PHP|_EOL {}":                                   "",
		"<?php\ntrait PHP|_EOL {}":                                       "",
		"<?php\nenum A implements PHP|_EOL {}":                           "",
		"<?php\nenum PHP|_EOL {}":                                        "",
		"<?php\nf(PHP|_EOL: 1);":                                         "",
		"<?php\nnew PHP|_EOL;":                                           "",
		"<?php\nfunction f(PHP|_EOL $a) {}":                              "",
		"<?php\n// see PHP|_EOL":                                         "PHP_EOL",
		"<?php\nnamespace Foo;\n// see ON|LY":                            `Foo\ONLY`,
		"<?php\nnamespace App;\nclass Own { /** see MI|NE */ const A; }": `App\Own::MINE`,
		"<?php\nnamespace Foo;\ndefined('PHP|_EOL');":                    "PHP_EOL",
		"<?php\nnamespace App;\ndefined('Foo\\BA|RX');":                  `Foo\BARX`,
	} {
		if got := fqnOf(nameAtMark(t, marked).StandaloneSymbol(r)); got != want {
			t.Errorf("%q: StandaloneSymbol = %q, want %q", marked, got, want)
		}
	}
}
