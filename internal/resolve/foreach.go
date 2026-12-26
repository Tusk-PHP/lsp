package resolve

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

// enclosingReturnType is the declared return type of the method or function
// at pos, preferring its PHPDoc where that says more.
func (r *Resolver) enclosingReturnType(lines []string, pos textpos.Position, file *parser.FileNode) ResolvedType {
	if file == nil {
		return ResolvedType{}
	}
	native, doc := "", ""
	owner := FindEnclosingClass(file, pos)
	if m := FindEnclosingMethod(file, pos); m != nil && (m.EndLine == 0 || pos.Line <= m.EndLine) {
		native, doc = m.ReturnType.Name, m.DocComment
	} else {
		owner = ""
		for i := range file.Functions {
			fn := &file.Functions[i]
			if pos.Line >= fn.StartLine && (fn.EndLine == 0 || pos.Line <= fn.EndLine) {
				native, doc = fn.ReturnType.Name, fn.DocComment
			}
		}
	}
	raw := r.preferDocType(native, parser.ParseDocBlock(doc).Return.Type, nil, owner)
	if raw == "" {
		return ResolvedType{}
	}
	return r.resolveDocTypeIn(raw, owner, file)
}

// resolveForeachValueType finds the nearest foreach before pos that binds
// varPrefix as its value or key variable and returns the value or key type
// of what it iterates, or the one a `@var Type $name` on the loop declares.
func (r *Resolver) resolveForeachValueType(varPrefix string, lines []string, pos textpos.Position, file *parser.FileNode, vs variableScope) ResolvedType {
	t := r.syntaxTree(lines, file)
	off := t.offset(pos)
	ctx := ExprContext{Lines: lines, Pos: pos, File: file}
	for i := len(t.foreaches) - 1; i >= 0; i-- {
		f := t.foreaches[i]
		if f.Start > off {
			continue
		}
		line, col := t.lines.Position(f.Start)
		if line < vs.firstLine || line < pos.Line-200 {
			break
		}
		if !vs.inOwnScope(textpos.Position{Line: line, Character: col}) {
			continue
		}
		isKey := f.Key != nil && t.isVariable(f.Key, varPrefix)
		path, destructured := t.destructuredPath(f.Value, varPrefix)
		if !isKey && !destructured && !t.isVariable(f.Value, varPrefix) {
			continue
		}
		if declared := r.foreachVarDoc(t, f, varPrefix); declared != "" {
			if rt := r.declaredVarType(declared, pos, file); !rt.IsEmpty() {
				return rt
			}
		}
		iterableType := r.iterableType(t, f.Subject, ctx)
		if iterableType.IsEmpty() {
			continue
		}
		k, v, ok := r.IterableTypes(iterableType)
		switch {
		case isKey && ok:
			return k
		case isKey:
			continue
		case !ok:
			v = arrayElementType(iterableType)
		}
		return r.elementAt(v, path)
	}
	return ResolvedType{}
}

// foreachVarDoc returns the type that a `@var Type $name` in the doc comment
// of the loop f declares for name. In a template the comment may have PHP tags
// of its own, with nothing but space between them and the loop.
func (r *Resolver) foreachVarDoc(t *syntaxTree, f *ast.Foreach, name string) string {
	if end, ok := t.firstVarDocEnd()[name]; !ok || end > f.Start {
		return ""
	}
	path := t.path(f.Start)
	for i := len(path) - 1; i >= 0; i-- {
		stmts, ok := statementsOf(path[i])
		if !ok {
			continue
		}
		k := slices.Index(stmts, ast.Stmt(f))
		if k < 0 {
			continue
		}
		from := path[i].Bounds().Start
		for k--; k >= 0; k-- {
			if html, ok := stmts[k].(*ast.InlineHTML); !ok || strings.TrimSpace(t.text(html)) != "" {
				from = stmts[k].Bounds().End
				break
			}
		}
		declared := ""
		for _, doc := range t.docsBetween(from, f.Start) {
			if d := r.docVarType(t, doc.Doc, name, false); d != "" {
				declared = d
			}
		}
		return declared
	}
	return ""
}

func (t *syntaxTree) destructuredPath(pattern ast.Expr, name string) ([]string, bool) {
	var found []string
	t.eachDestructured(pattern, nil, func(v *ast.Variable, path []string) {
		if found == nil && t.text(v) == name {
			found = path
		}
	})
	return found, found != nil
}

func (t *syntaxTree) isVariable(e ast.Expr, name string) bool {
	v, ok := e.(*ast.Variable)
	return ok && t.text(v) == name
}

func (r *Resolver) iterableType(t *syntaxTree, e ast.Expr, ctx ExprContext) ResolvedType {
	if rt := r.typeOf(t, e, nil, ctx); !rt.IsEmpty() {
		return rt
	}
	call, ok := e.(*ast.Call)
	if !ok || r.Index == nil {
		return ResolvedType{}
	}
	name, ok := call.Callee.(*ast.ConstFetch)
	if !ok {
		return ResolvedType{}
	}
	return r.FunctionTypeForCall(r.typedFunction(t.text(name), ctx.File, t.namespaceAt(ctx.File, name)), ctx.File, nil)
}
