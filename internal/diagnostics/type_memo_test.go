package diagnostics

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

func TestMemoizeTypeResolverAsksOncePerRun(t *testing.T) {
	calls := 0
	typeOf := MemoizeTypeResolver(func(file *parser.FileNode, e ast.Expr) resolve.ResolvedType {
		calls++
		return resolve.ResolvedType{FQN: e.Bounds().Text(file.Source) + "@" + file.Source[len("<?php\n"):len("<?php\n")+2]}
	})
	v1 := parser.ParseFile("<?php\nv1($a, $b);\n", token.Latest)
	args := v1.Tree.Stmts[0].(*ast.ExprStmt).Expr.(*ast.Call).Args.Args
	for i := 0; i < 3; i++ {
		if got := typeOf(v1, args[0].Value).FQN; got != "$a@v1" {
			t.Fatalf("got %q", got)
		}
	}
	typeOf(v1, args[1].Value)
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	v2 := parser.ParseFile("<?php\nv2($a, $b);\n", token.Latest)
	if got := typeOf(v2, v2.Tree.Stmts[0].(*ast.ExprStmt).Expr.(*ast.Call).Args.Args[0].Value).FQN; got != "$a@v2" || calls != 3 {
		t.Fatalf("got %q after %d calls", got, calls)
	}
	if MemoizeTypeResolver(nil) != nil {
		t.Fatal("nil resolver should stay nil")
	}
}
