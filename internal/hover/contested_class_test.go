package hover

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestHoverInAStubDescribesTheStub(t *testing.T) {
	const real, stub = "file:///app/src/Access.php", "file:///app/tests/Access.php"
	stubSrc := `<?php
/** The stub. */
class Access extends StubBase {
    public function shared(): string { return self::class . $this->shared(); }
    public function make(Access $a) { return parent::shared(); }
}
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/src/bases.php", "<?php\nclass Base { /** The class's. */ public function shared(): int {} }\nclass StubBase { /** The base's. */ public function shared(): string {} }\n")
	idx.IndexFile(real, "<?php\n/** The class. */\nclass Access extends Base { public function shared(): int {} }\n")
	idx.IndexFile(stub, stubSrc)
	p := NewProvider(idx, nil, "none")
	at := func(uri, src, needle string) string {
		t.Helper()
		before, _, ok := strings.Cut(src, needle)
		if !ok {
			t.Fatalf("no %q", needle)
		}
		line := strings.Count(before, "\n")
		h := p.GetHover(uri, src, protocol.Position{Line: line, Character: len(before) - strings.LastIndexByte(before, '\n')})
		if h == nil {
			return ""
		}
		return h.Contents.Value
	}
	for needle, want := range map[string]string{
		"self::":    "The stub.",
		"parent::":  "StubBase",
		"shared();": "The base's.",
		"shared():": "The base's.",
		"$a)":       "The stub.",
	} {
		if got := at(stub, stubSrc, needle); !strings.Contains(got, want) {
			t.Errorf("hover on %s has no %q:\n%s", needle, want, got)
		}
	}
	if got := at(stub, stubSrc, "shared();"); !strings.Contains(got, "Overrides `StubBase::shared`") || !strings.Contains(got, "string") {
		t.Errorf("the stub's method is described as the class's:\n%s", got)
	}
	use := "<?php\nfunction f(Access $x) { $x->shared(); }\n"
	if got := at("file:///app/src/use.php", use, "shared()"); !strings.Contains(got, "Overrides `Base::shared`") || !strings.Contains(got, "int") {
		t.Errorf("elsewhere the class's method is the one described:\n%s", got)
	}
}
