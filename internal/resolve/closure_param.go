package resolve

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// ClosureParamSite is a closure parameter declared without a type, and the
// call the closure is passed to, for Engine.ClosureParam.
type ClosureParamSite struct {
	// Name is the parameter's, without its $.
	Name string
	// Callee is the method or function the closure is passed to, and
	// Receiver the class a method is called on.
	Callee   *symbols.Symbol
	Receiver ResolvedType
	// Class is the class the closure is written in, "" outside one.
	Class string
}

// injectedParam asks Engine.ClosureParam about param, a parameter of a
// closure declared without a type that the call's own signature doesn't
// type either.
func (r *Resolver) injectedParam(param *scope.Binding, lines []string, file *parser.FileNode) ResolvedType {
	if r.ClosureParam == nil {
		return ResolvedType{}
	}
	m := r.closureContext(param.Scope, lines, file)
	if m.callee == nil {
		return ResolvedType{}
	}
	at := param.Decl.Start
	return r.ClosureParam(r, ClosureParamSite{
		Name:     param.Name[1:],
		Callee:   m.callee,
		Receiver: m.receiver,
		Class:    FindEnclosingClass(file, at),
	})
}
