package completion

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/framework/pest"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// `$this` is offered in a Pest test's closure, with what its test case and
// traits have, protected members too.
func TestCompletionInAPestClosure(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/tests/TestCase.php", "<?php\nnamespace Tests;\nclass TestCase { protected function signIn() {} private function hidden() {} }\ntrait Refreshes { public function refresh() {} }\n")
	bindings := pest.NewBindings()
	bindings.IndexFile("file:///app/tests/Pest.php", "<?php uses(Tests\\TestCase::class, Tests\\Refreshes::class)->in('Feature');", nil)
	ca := container.NewContainerAnalyzer(idx, t.TempDir(), "none")
	ca.SetPest(bindings)
	p := NewProvider(idx, ca, "none")
	for _, c := range []struct {
		uri, src   string
		want, none []string
	}{
		{"file:///app/tests/Feature/ATest.php", "<?php\nit('x', function () {\n    $this->|\n});\n", []string{"signIn", "refresh"}, []string{"hidden"}},
		{"file:///app/tests/Feature/ATest.php", "<?php\nit('x', function () {\n    $th|\n});\n", []string{"$this"}, nil},
		{"file:///app/tests/Feature/ATest.php", "<?php\nit('x', function () {\n    |\n});\n", []string{"$this"}, nil},
		{"file:///app/tests/Feature/ATest.php", "<?php\nit('x', static function () {\n    $th|\n});\n", nil, []string{"$this"}},
		{"file:///app/tests/Feature/ATest.php", "<?php\n$th|\n", nil, []string{"$this"}},
		{"file:///app/tests/Unit/ATest.php", "<?php\nit('x', function () {\n    $this->|\n});\n", nil, []string{"signIn"}},
	} {
		before, after, _ := strings.Cut(c.src, "|")
		line := strings.Count(before, "\n")
		pos := protocol.Position{Line: line, Character: len(before) - strings.LastIndex(before, "\n") - 1}
		var labels []string
		for _, it := range p.GetCompletions(c.uri, before+after, pos) {
			labels = append(labels, it.Label)
		}
		for _, w := range c.want {
			if !slices.Contains(labels, w) {
				t.Errorf("%s in %s: no %s", c.src, c.uri, w)
			}
		}
		for _, n := range c.none {
			if slices.Contains(labels, n) {
				t.Errorf("%s in %s: offers %s", c.src, c.uri, n)
			}
		}
	}
}
