package checks

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

func unknownMembersIn(idx *symbols.Index, uri, src string, vars map[string]string) []string {
	rule := &UnknownMemberRule{TypeResolver: typesByText(func(expr string) string { return vars[expr] })}
	return unknownMemberMessages(rule.Check(parser.ParseFile(src, token.Latest), src, idx.In(uri)))
}

func TestAStubHidesNoMemberOfTheClass(t *testing.T) {
	const real, stub, use = "file:///app/core/Access.php", "file:///app/modules/tests/Access.php", "file:///app/use.php"
	src := map[string]string{
		real: "<?php\ntrait Says { function t() {} }\nclass Access { use Says; function needsRebuild() { $this->t(); self::make(); $this->onlyStub(); } static function make() {} }\n",
		stub: "<?php\nclass Access { function onlyStub() { $this->onlyStub(); $this->needsRebuild(); } }\n",
		use:  "<?php\n$a->needsRebuild(); $a->t(); $a->onlyStub();\n",
	}
	for _, order := range [][]string{{real, stub, use}, {stub, real, use}} {
		idx := symbols.NewIndex()
		for _, uri := range order {
			idx.IndexFile(uri, src[uri])
		}
		vars := map[string]string{"$a": "Access", "$this": "Access"}
		for uri, want := range map[string][]string{
			real: {"Unknown member 'onlyStub' on 'Access'"},
			stub: {"Unknown member 'needsRebuild' on 'Access'"},
			use:  {"Unknown member 'onlyStub' on 'Access'"},
		} {
			if got := unknownMembersIn(idx, uri, src[uri], vars); !slices.Equal(got, want) {
				t.Errorf("in %s: %v, want %v", uri, got, want)
			}
		}
	}
}

func TestAMemberOfARivalDeclarationIsKnown(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a/all.php", `<?php
class Old { function fromParent() {} }
trait Bits { function fromTrait() {} }
trait Inner { function innerA() {} }
trait Outer { use Inner; function outer() {} }
trait Direct { use Extra; function directA() {} }
trait Extra { function extra() {} }
class Two extends Old { use Bits; function onlyA() {} }
class Open extends Gone {}
class Traited { use Outer, Direct; }
class Twice { use Outer, Direct; function own() {} }
class Sub extends Two {}
`)
	idx.IndexFile("file:///b/all.php", `<?php
class Two { function onlyB() {} }
class Open { function b() {} }
trait Inner { function innerB() {} }
trait Direct { function directB() {} }
`)
	src := `<?php
$two->onlyA(); $two->onlyB(); $two->fromParent(); $two->fromTrait(); $two->neither();
$sub->onlyA(); $sub->nor();
$open->anything();
$traited->innerA(); $traited->innerB(); $traited->directA(); $traited->directB(); $traited->extra(); $traited->nowhere();
$twice->nothing();
`
	got := unknownMembersIn(idx, "file:///use.php", src, map[string]string{"$two": "Two", "$sub": "Sub", "$open": "Open", "$traited": "Traited", "$twice": "Twice"})
	want := []string{"Unknown member 'neither' on 'Two'", "Unknown member 'nor' on 'Sub'", "Unknown member 'nowhere' on 'Traited'", "Unknown member 'nothing' on 'Twice'"}
	if !slices.Equal(got, want) {
		t.Errorf("only what no declaration has is missing:\n got %v\nwant %v", got, want)
	}
}

func TestAnUnknownTraitOfARivalLeavesItsMembersOpen(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", "<?php class A { use NotIndexed; }")
	idx.IndexFile("file:///b.php", "<?php class A {}")
	if got := unknownMembersIn(idx, "file:///use.php", "<?php\n$a->maybe();\n", map[string]string{"$a": "A"}); len(got) != 0 {
		t.Errorf("reported %v", got)
	}
}
