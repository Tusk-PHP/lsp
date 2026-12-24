package diagnostics

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

func TestEachFileIsCheckedAgainstItsOwnDeclaration(t *testing.T) {
	const real, stub = "file:///app/src/Access.php", "file:///app/tests/Access.php"
	src := map[string]string{
		"file:///app/src/types.php": "<?php\nclass Left { function left() {} }\nclass Right { function right() {} }\n",
		real:                        "<?php\nclass Access {\n    function side(): Left { return new Left(); }\n    function run() { $this->side()->left(); $this->side()->right(); }\n}\n",
		stub:                        "<?php\nclass Access {\n    function side(): Right { return new Right(); }\n    function run() { $this->side()->left(); $this->side()->right(); }\n}\n",
	}
	idx := symbols.NewIndex()
	for uri, text := range src {
		idx.IndexFile(uri, text)
	}
	idx.MarkReady()
	p := newTestProviderOn(idx)
	p.ResolveTypes(nil)
	for uri, want := range map[string]string{real: "Unknown member 'right' on 'Left'", stub: "Unknown member 'left' on 'Right'"} {
		var all, native []string
		for _, d := range p.AnalyzeAll(uri, src[uri]) {
			if d.Code == string(rule.UnknownMember) {
				all = append(all, d.Message)
			}
		}
		for _, f := range p.NativeFindings(uri, src[uri]) {
			if f.Code == rule.UnknownMember {
				native = append(native, f.Message)
			}
		}
		if !slices.Equal(all, []string{want}) || !slices.Equal(native, all) {
			t.Errorf("in %s: %v and %v, want %q", uri, all, native, want)
		}
	}
}

func TestBuilderModelsAreReadFromTheFilesOwnDeclaration(t *testing.T) {
	const real, stub = "file:///app/src/Access.php", "file:///app/tests/Access.php"
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/src/Model.php", "<?php\nnamespace Illuminate\\Database\\Eloquent;\nclass Model { /** @return Builder<static> */ public static function query() {} }\n/** @template T */\nclass Builder { /** @return $this */ public function where($a, $b) {} }\n")
	idx.IndexFile(real, "<?php class Access { public static function query() {} }")
	idx.IndexFile(stub, "<?php class Access extends \\Illuminate\\Database\\Eloquent\\Model {}")
	p := newTestProviderOn(idx)
	p.ResolveTypes(nil)
	file := parser.ParseFile("<?php\nAccess::query()->where('x', 1);\n", token.Latest)
	var receiver ast.Expr
	ast.Walk(file.Tree, func(n ast.Node) bool {
		if call, ok := n.(*ast.StaticCall); ok {
			receiver = call
		}
		return true
	})
	for uri, want := range map[string]string{real: "", stub: "Access"} {
		if got := p.ruleOptions(p.settings.Load().cfg, uri, nil, false).BuilderModelResolver(file, receiver); got.FQN != want {
			t.Errorf("in %s the query is on model %q, want %q", uri, got.FQN, want)
		}
	}
}
