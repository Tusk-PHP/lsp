package diagnostics

import (
	"github.com/Tusk-PHP/lsp/internal/checks"
	"github.com/Tusk-PHP/lsp/internal/container"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

// ResolveTypes turns on the type-aware rules (unknown members, argument
// counts, named arguments, builder columns and relations and the like): it
// sets TypeResolver and BuilderModelResolver to the engine's own type
// resolution over p's index, with container calls typed from ca when it
// isn't nil.
func (p *Provider) ResolveTypes(ca *container.ContainerAnalyzer) {
	engine := container.NewEngine(p.index, ca)
	p.TypeResolver = engine.DiagnosticType
	p.BuilderModelResolver = func(file *parser.FileNode, receiver ast.Expr) frameworklaravel.QueriedModel {
		return frameworklaravel.BuilderModel(engine.Resolver(), p.index, file, receiver)
	}
	p.typesSeeing = func(index *symbols.Index) (checks.TypeResolver, checks.ModelResolverFunc) {
		return func(file *parser.FileNode, node ast.Expr) resolve.ResolvedType {
				return engine.ResolverSeeing(index).NodeType(file, node)
			}, func(file *parser.FileNode, receiver ast.Expr) frameworklaravel.QueriedModel {
				return frameworklaravel.BuilderModel(engine.ResolverSeeing(index), index, file, receiver)
			}
	}
}
