package resolve

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/parser/ast"
)

// frameworkGlobalType types a variable that a `global` statement brings into
// the scope, and nothing has assigned to since, from the global variables
// the framework sets up (Engine.GlobalType).
func (r *Resolver) frameworkGlobalType(varName string, lines []string, file *parser.FileNode, vs variableScope) ResolvedType {
	if r.GlobalType == nil || !r.declaredGlobal(lines, file, vs) {
		return ResolvedType{}
	}
	declared := r.GlobalType(varName)
	if declared == "" {
		return ResolvedType{}
	}
	return r.resolveWrittenIn(r.parseType(declared), "", file)
}

// declaredGlobal reports whether the value read is the one a `global`
// statement brings in: its declaration is the only write that reaches the
// read.
func (r *Resolver) declaredGlobal(lines []string, file *parser.FileNode, vs variableScope) bool {
	b := vs.binding
	if b == nil || vs.reach.Latest != scope.DeclWrite || !vs.reach.Single() {
		return false
	}
	tree := r.syntaxTree(lines, file)
	for _, n := range tree.path(tree.offset(b.Decl.Start)) {
		if _, ok := n.(*ast.Global); ok {
			return true
		}
	}
	return false
}
