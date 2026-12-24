package completion

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestThisAndSelfInAStubOfferItsMembers(t *testing.T) {
	const real, stub = "file:///app/src/Access.php", "file:///app/tests/Access.php"
	idx := symbols.NewIndex()
	idx.IndexFile(real, "<?php\nclass Access { public function ofClass() {} public static function classMake() {} }\n")
	stubSrc := "<?php\nclass Access {\n    public function ofStub() {\n        $this->;\n        self::;\n    }\n    public static function stubMake() {}\n}\n"
	idx.IndexFile(stub, stubSrc)
	p := NewProvider(idx, nil, "none")
	labels := func(uri, src, needle string) []string {
		before, _, _ := strings.Cut(src, needle)
		pos := protocol.Position{Line: strings.Count(before, "\n"), Character: len(before) - strings.LastIndexByte(before, '\n') - 1 + len(needle)}
		var out []string
		for _, item := range p.GetCompletions(uri, src, pos) {
			out = append(out, item.Label)
		}
		return out
	}
	for _, c := range []struct{ uri, src, needle, has, hasNot string }{
		{stub, stubSrc, "$this->", "ofStub", "ofClass"},
		{stub, stubSrc, "self::", "stubMake", "classMake"},
		{"file:///app/src/use.php", "<?php\nfunction f(Access $a) { $a->; }\n", "$a->", "ofClass", "ofStub"},
	} {
		if got := labels(c.uri, c.src, c.needle); !slices.Contains(got, c.has) || slices.Contains(got, c.hasNot) {
			t.Errorf("%s in %s offers %v, want %s and not %s", c.needle, c.uri, got, c.has, c.hasNot)
		}
	}
}
