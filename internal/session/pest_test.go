package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

const pestStub = `<?php
/** @param-closure-this \PHPUnit\Framework\TestCase $closure */
function it(string $description, ?\Closure $closure = null) {}
/** @param-closure-this \PHPUnit\Framework\TestCase $closure */
function beforeEach(?\Closure $closure = null) {}
function pest() {}
`

// Every feature sees the test case tests/Pest.php binds a test's `$this` to.
func TestPestTests(t *testing.T) {
	const (
		config = "file:///app/tests/Pest.php"
		base   = "file:///app/tests/TestCase.php"
		test   = "file:///app/tests/Feature/ProfileTest.php"
	)
	ws := workspace.New(workspace.Options{RootPath: t.TempDir(), Framework: "none"})
	ws.Index.IndexFileWithSource("file:///app/vendor/pestphp/pest/src/Functions.php", pestStub, symbols.SourceVendor)
	ws.Index.IndexFileWithSource("file:///app/vendor/phpunit/phpunit/src/Framework/TestCase.php", "<?php\nnamespace PHPUnit\\Framework;\nabstract class TestCase {}\n", symbols.SourceVendor)
	s := New(ws, Options{})
	caseSrc := "<?php\nnamespace Tests;\nclass Response { public function assertOk() {} }\nabstract class TestCase extends \\PHPUnit\\Framework\\TestCase {\n    protected function patch(string $uri): Response {}\n}\nclass Other { public function patch() {} }\n"
	ws.IndexFile(base, caseSrc)
	ws.IndexFile(config, "<?php\npest()->extend(Tests\\TestCase::class)->in('Feature');\n")
	src := "<?php\nbeforeEach(function () {\n    $this->user = 1;\n});\nit('updates', function () {\n    $this->patch('/profile')->assertOk();\n    $this->plugged($this->user);\n});\n"
	ws.IndexFile(test, src)
	ws.Index.MarkReady()

	if h := s.Hover().GetHover(test, src, position(t, src, "patch(", false)); h == nil || !strings.Contains(h.Contents.Value, "Response") {
		t.Errorf("hover = %+v", h)
	}
	if loc := s.Analyzer().FindDefinition(test, src, position(t, src, "patch(", false)); loc == nil || loc.URI != base || loc.Range.Start.Line != 4 {
		t.Errorf("definition = %+v", loc)
	}
	if loc := s.Analyzer().FindDefinition(test, src, position(t, src, "assertOk", false)); loc == nil || loc.URI != base {
		t.Errorf("definition of a chained call = %+v", loc)
	}
	items := s.Completion().GetCompletions(test, src, position(t, src, "$this->patch('/profile')->", true))
	if !slices.ContainsFunc(items, func(it protocol.CompletionItem) bool { return it.Label == "assertOk" }) {
		t.Errorf("completion = %+v", items)
	}
	// From the test case's own declaration, so the test is another file.
	refs := s.Analyzer().FindReferences(base, caseSrc, position(t, caseSrc, "patch", false))
	if !slices.ContainsFunc(refs, func(l protocol.Location) bool { return l.URI == test }) {
		t.Errorf("references = %+v, want the test's", refs)
	}
	for _, f := range s.NativeFindings(test, src) {
		t.Errorf("unexpected finding: %+v", f)
	}

	ws.IndexFile(config, "<?php\n")
	if loc := s.Analyzer().FindDefinition(test, src, position(t, src, "assertOk", false)); loc != nil {
		t.Errorf("definition after the binding is gone = %+v", loc)
	}
}
