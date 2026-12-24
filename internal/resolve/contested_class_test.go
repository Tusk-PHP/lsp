package resolve

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

func TestThisInAStubIsTheStub(t *testing.T) {
	const real, stub = "file:///app/src/Access.php", "file:///app/tests/Access.php"
	stubSrc := `<?php
class Access {
    public function shared(): string {}
    public function run() {
        $got = $this->shared();
        echo $got;
    }
}
`
	idx := symbols.NewIndex()
	idx.IndexFile(real, "<?php class Access { public function shared(): int {} }")
	idx.IndexFile(stub, stubSrc)
	file := parser.ParseFile(stubSrc, token.Latest)
	e := NewEngine(idx)
	typeOf := func(r *Resolver) string {
		return r.ResolveVariableType("$got", r.Lines(stubSrc), textpos.Position{Line: 5, Character: 14}, file)
	}
	// One engine keeps answers for both, which must not be mixed up.
	for range 2 {
		if got := typeOf(e.Resolver()); got != "int" {
			t.Errorf("anywhere else Access::shared() gives %q, want the class's int", got)
		}
		for _, r := range []*Resolver{e.ResolverFor(stub, stubSrc), e.ResolverFor(stub, stubSrc).Fork(), e.ResolverSeeing(idx.In(stub))} {
			if got := typeOf(r); got != "string" {
				t.Errorf("in the stub $this->shared() gives %q, want its own string", got)
			}
		}
	}
}
