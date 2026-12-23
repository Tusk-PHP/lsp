package resolve

import (
	"slices"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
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
	// Index is the parameter's position.
	Index int
	// Function is the function the closure is passed to, as written, when
	// it isn't passed to a method. The project may not declare it: Callee is
	// nil then.
	Function string
	// Args are the call's arguments, in Source, and Closure the one that is
	// the closure.
	Args    []*ast.Arg
	Closure *ast.Arg
	Source  string
}

// ClosureThisSite is the call a closure is passed to, in File, for
// Engine.ClosureThis.
type ClosureThisSite struct {
	// URI is the file's.
	URI  string
	File *parser.FileNode
	// Call is the call, in Source, and Callee what it calls, or nil when that
	// isn't known.
	Call   ast.Expr
	Callee *symbols.Symbol
	Source string
}

// CallbackParamSite is a parameter declared without a type of a function
// (Class is empty) or a method, for Engine.CallbackParam. Both are fully
// qualified.
type CallbackParamSite struct {
	Class, Function string
	Index           int
}

// injectedParam asks Engine.ClosureParam about param, a parameter of a
// closure declared without a type that the call's own signature doesn't
// type either.
func (r *Resolver) injectedParam(param *scope.Binding, lines []string, file *parser.FileNode) ResolvedType {
	if r.ClosureParam == nil {
		return ResolvedType{}
	}
	m := r.closureContext(param.Scope, lines, file)
	if !m.called {
		return ResolvedType{}
	}
	at := param.Decl.Start
	return r.ClosureParam(r, ClosureParamSite{
		Name:     param.Name[1:],
		Callee:   m.callee,
		Receiver: m.receiver,
		Class:    FindEnclosingClass(file, at),
		Index:    closureParamIndex(param),
		Function: m.function,
		Args:     m.args,
		Closure:  m.arg,
		Source:   r.JoinLines(lines),
	})
}

// callbackParamType asks Engine.CallbackParam about a parameter of the
// function or method around pos that declares no type.
func (r *Resolver) callbackParamType(varName string, pos textpos.Position, file *parser.FileNode, vs variableScope) ResolvedType {
	if r.CallbackParam == nil || vs.binding == nil || vs.binding.Kind != scope.BindingParameter {
		return ResolvedType{}
	}
	site := CallbackParamSite{}
	var params []parser.ParamNode
	switch vs.binding.Scope.Kind {
	case scope.ScopeMethod:
		if method := FindEnclosingMethod(file, pos); method != nil {
			site.Class, site.Function, params = FindEnclosingClass(file, pos), method.Name, method.Params
		}
	case scope.ScopeFunction:
		for _, fn := range file.Functions {
			if pos.Line >= fn.StartLine && (fn.EndLine == 0 || pos.Line <= fn.EndLine) {
				site.Function, params = fn.FullName, fn.Params
			}
		}
	}
	if site.Index = slices.IndexFunc(params, func(p parser.ParamNode) bool { return p.Name == varName }); site.Index >= 0 {
		return r.CallbackParam(r, site)
	}
	return ResolvedType{}
}

// DocType resolves a PHPDoc type written in file.
func (r *Resolver) DocType(raw string, file *parser.FileNode) ResolvedType {
	return r.resolveDocType(raw, file)
}
