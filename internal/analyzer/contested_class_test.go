package analyzer

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

func TestNavigationInAStubStaysInTheStub(t *testing.T) {
	const real, stub = "file:///app/src/Access.php", "file:///app/tests/Access.php"
	stubSrc := `<?php
class Access extends StubBase implements Runs {
    use StubSays { said as told; }
    public function shared(): string { return $this->shared(); }
    public $own;
    public function make() { new self(); parent::base(); $this->told(); }
}
`
	a, _ := setupRenameAnalyzer(map[string]string{
		"file:///app/src/bases.php":   "<?php\ninterface Runs { public function run(); }\nclass Base { public function base() {} }\n",
		"file:///app/tests/bases.php": "<?php\nclass StubBase { public function base() {} }\ntrait StubSays { public function said() {} }\n",
		real:                          "<?php\nclass Access extends Base { public function shared(): int {} public $own; public function run() {} }\n",
		stub:                          stubSrc,
	})
	pos := func(needle string) protocol.Position {
		t.Helper()
		before, _, ok := strings.Cut(stubSrc, needle)
		if !ok {
			t.Fatalf("no %q", needle)
		}
		return protocol.Position{Line: strings.Count(before, "\n"), Character: len(before) - strings.LastIndexByte(before, '\n')}
	}
	for needle, want := range map[string]string{
		"shared();": stub, "shared():": stub, "self()": stub, "$own;": stub,
		"parent::": "file:///app/tests/bases.php", "base()": "file:///app/tests/bases.php", "told()": "file:///app/tests/bases.php",
	} {
		if loc := a.FindDefinition(stub, stubSrc, pos(needle)); needle != "$own;" && (loc == nil || loc.URI != want) {
			t.Errorf("definition of %s is %v, want one in %s", needle, loc, want)
		}
		if needle == "self()" || needle == "parent::" {
			continue // keywords, which have no references of their own
		}
		r := a.engine.ResolverFor(stub, stubSrc)
		if sym := a.resolveSymbolAt(r, &sourcectx.Analyze(a.index, stub, stubSrc, pos(needle)).NameContext, stubSrc); sym == nil || sym.URI != want {
			t.Errorf("the symbol at %s is %v, want one in %s", needle, sym, want)
		}
	}
	var edits int
	for _, action := range a.implementMissingMethodsCodeActions(stub, stubSrc, sourcectx.Analyze(a.index, stub, stubSrc, pos("Access")).File, nil, pos("Access")) {
		for _, edit := range action.Edit.Changes[stub] {
			if strings.Contains(edit.NewText, "function run(") {
				edits++
			}
		}
	}
	if edits != 1 {
		t.Error("the class's run() is taken for the stub's, so it isn't offered")
	}
}
