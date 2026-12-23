package resolve

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/scope"
)

// templateVarType types a variable a template gets from what renders it
// (Engine.TemplateVar): one read in the file's own scope, outside any
// function, that nothing in the file assigns. A docblock or an assignment
// in the template is read before this is asked, so it wins.
func (r *Resolver) templateVarType(varName string, file *parser.FileNode, vs variableScope) ResolvedType {
	if !r.knowsTemplateVars() || file == nil || file.Source != r.uriSource {
		return ResolvedType{}
	}
	if vs.own == nil || vs.own.Kind != scope.ScopeFile {
		return ResolvedType{}
	}
	if vs.binding != nil {
		return ResolvedType{} // the template assigns it somewhere
	}
	exit, ok := r.enterResolution("template|" + r.uri)
	if !ok {
		return ResolvedType{}
	}
	defer exit()
	return r.TemplateVar(r, r.uri, varName)
}

// InFile moves the request to the file at uri whose text is source, so a
// framework typing what a template is passed can type it where it's written,
// with the same guard against cycles; the returned function moves it back.
func (r *Resolver) InFile(uri, source string) (back func()) {
	oldURI, oldSource := r.uri, r.uriSource
	r.uri, r.uriSource, r.uriFile = uri, source, nil
	return func() { r.uri, r.uriSource, r.uriFile = oldURI, oldSource, nil }
}

// Cuts counts the answers this request's guard against cycles cut short, so
// a caller can tell whether an answer is complete enough to keep.
func (r *Resolver) Cuts() int {
	return r.cuts
}

// Generalized returns rt without its literal values: `false` is bool, `'a'`
// string, as a variable holding one may hold others.
func (rt ResolvedType) Generalized() ResolvedType {
	return rt.generalized()
}

// ArrayShape returns the array shape with fields.
func ArrayShape(fields []ShapeEntry) ResolvedType {
	return ResolvedType{FQN: "array", Fields: fields, Shape: shapeString("array", "array{", fields)}
}

// knowsTemplateVars reports whether this request can ask for the variables
// a template is given: it knows its URI and a framework answers.
func (r *Resolver) knowsTemplateVars() bool {
	return r.TemplateVar != nil && r.uri != ""
}
