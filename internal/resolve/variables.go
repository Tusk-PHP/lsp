package resolve

import (
	"strconv"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// ResolveVariableTypeTyped infers the type of a variable preserving generic context.
// Used by the typed chain resolver so that $categories = Category::query()->get()
// results in $categories having type Collection<int, Category>.
func (r *Resolver) ResolveVariableTypeTyped(varName string, lines []string, pos textpos.Position, file *parser.FileNode) ResolvedType {
	if varName == "$this" || file == nil {
		return r.resolveVariableTypeTypedBase(varName, lines, pos, file, variableScope{})
	}
	vs := r.variableScopeAt(varName, lines, pos)
	if rt, ok := r.reachingType(varName, lines, pos, file, vs); ok {
		return rt
	}
	key, memo := r.varMemoKeyAt(vs, varName, lines, pos, file)
	// An answer a guard against cycles cut short isn't kept. Guards tripped
	// by other requests at the same time only cost a missed cache entry.
	cutsBefore := r.cuts
	if memo {
		if rt, ok := r.varMemoGet(lines, key); ok {
			return rt
		}
	}
	rt := r.resolveVariableTypeTypedBase(varName, lines, pos, file, vs)
	// What asserting calls, @param-out and self-out since its last
	// assignment say about it.
	rt = r.narrowVariable(varName, rt, lines, pos, file)
	if memo && r.cuts == cutsBefore {
		r.varMemoPut(lines, key, rt)
	}
	if rt.IsEmpty() {
		// Not kept with the answers above: it depends on the file's URI.
		rt = r.templateVarType(varName, file, vs)
	}
	return rt
}

func (r *Resolver) resolveVariableTypeTypedBase(varName string, lines []string, pos textpos.Position, file *parser.FileNode, vs variableScope) ResolvedType {
	exit, ok := r.enterResolution("typed|" + varName + "|" + strconv.Itoa(pos.Line) + ":" + strconv.Itoa(pos.Character))
	if !ok {
		return ResolvedType{}
	}
	defer exit()

	if file == nil {
		return ResolvedType{}
	}

	// Special case: $this, unless a closure is bound to another object.
	if varName == "$this" {
		if bound := r.closureThisAt(lines, pos, file); !bound.IsEmpty() {
			return bound
		}
		return r.thisType(lines, pos, file)
	}

	if vs.severalValues() {
		return r.reachingValuesType(varName, lines, pos, file, vs)
	}
	if vs.param != nil {
		return r.closureParamType(vs.param, lines, file)
	}
	if vs.capturedAt != nil {
		return r.ResolveVariableTypeTyped(varName, lines, *vs.capturedAt, file)
	}

	// Check parameter types
	if !vs.inClosure && !vs.reassigned {
		enclosingMethod := FindEnclosingMethod(file, pos)
		if enclosingMethod != nil {
			if rt := r.resolveMethodParamTypeTyped(enclosingMethod, varName, file); !rt.IsEmpty() {
				return rt
			}
		}
		for _, fn := range file.Functions {
			if pos.Line >= fn.StartLine && (fn.EndLine == 0 || pos.Line <= fn.EndLine) {
				if rt := r.resolveFunctionParamTypeTyped(&fn, varName, file); !rt.IsEmpty() {
					return rt
				}
			}
		}
		if rt := r.callbackParamType(varName, pos, file, vs); !rt.IsEmpty() {
			return rt
		}
	}

	bare := strings.TrimPrefix(varName, "$")
	varPrefix := "$" + bare

	// Check foreach loop value bindings: foreach ($iterable as $v) or foreach ($iterable as $k => $v)
	if rt := r.resolveForeachValueType(varPrefix, lines, pos, file, vs); !rt.IsEmpty() {
		return rt
	}

	tree := r.syntaxTree(lines, file)
	for i := pos.Line; i >= vs.firstLine && i >= pos.Line-200; i-- {
		if i >= len(lines) {
			continue
		}
		a, ok := vs.assignedValue(tree, i, varPrefix)
		if !ok {
			continue
		}
		if rt, ok := r.assignedType(varName, tree, a, lines, pos, file); ok {
			return rt
		}
		break
	}

	// Fall back to standard resolution
	fqn := r.resolveVariableTypePlain(varName, lines, pos, file, vs)
	if fqn == "" {
		if rt := r.frameworkGlobalType(varName, lines, file, vs); !rt.IsEmpty() {
			return rt
		}
	}
	// An `@var` says more than a name can: that it may be null, or several.
	if rt, ok := r.varAssertion(varName, pos, file, tree, tree.offset(textpos.Position{Line: vs.firstLine}), tree.offset(pos)); ok && rt.String() == fqn {
		return rt
	}
	return ResolvedType{FQN: fqn}
}

// arrayElementType extracts the value element type from an array ResolvedType.
// For array<K, V> returns V; for array<V> (single param) returns V.
func arrayElementType(rt ResolvedType) ResolvedType {
	if rt.FQN != "array" || len(rt.Params) == 0 {
		return ResolvedType{}
	}
	// array<K, V> — value is last param
	return rt.Params[len(rt.Params)-1]
}

// ResolveVariableType infers the type of a variable from context:
// method/function parameters, class properties, $var = new ClassName(...),
// @var annotations, and literal type inference.
func (r *Resolver) ResolveVariableType(varName string, lines []string, pos textpos.Position, file *parser.FileNode) string {
	if varName == "$this" || file == nil {
		return r.resolveVariableTypePlain(varName, lines, pos, file, variableScope{})
	}
	vs := r.variableScopeAt(varName, lines, pos)
	if rt, ok := r.reachingType(varName, lines, pos, file, vs); ok {
		return PlainTypeName(rt)
	}
	return r.resolveVariableTypePlain(varName, lines, pos, file, vs)
}

func (r *Resolver) resolveVariableTypePlain(varName string, lines []string, pos textpos.Position, file *parser.FileNode, vs variableScope) string {
	exit, ok := r.enterResolution("plain|" + varName + "|" + strconv.Itoa(pos.Line) + ":" + strconv.Itoa(pos.Character))
	if !ok {
		return ""
	}
	defer exit()

	if file == nil {
		return ""
	}

	// Special case: $this
	if varName == "$this" {
		return r.thisType(lines, pos, file).FQN
	}

	if vs.severalValues() {
		return PlainTypeName(r.ResolveVariableTypeTyped(varName, lines, pos, file))
	}
	if vs.param != nil {
		return r.closureParamType(vs.param, lines, file).String()
	}
	if vs.capturedAt != nil {
		return r.ResolveVariableType(varName, lines, *vs.capturedAt, file)
	}

	// 1. Check enclosing method/function parameter type hints
	if !vs.inClosure && !vs.reassigned {
		enclosingMethod := FindEnclosingMethod(file, pos)
		if enclosingMethod != nil {
			if typ := r.resolveMethodParamType(enclosingMethod, varName, file); typ != "" {
				return typ
			}
		}
		// Also check standalone function parameters
		for _, fn := range file.Functions {
			if pos.Line >= fn.StartLine && (fn.EndLine == 0 || pos.Line <= fn.EndLine) {
				if typ := r.resolveFunctionParamType(&fn, varName, file); typ != "" {
					return typ
				}
			}
		}
	}

	// 2. Check class properties, unless a local variable has this name
	if !vs.isLocal && !vs.inClosure {
		for _, cls := range file.Classes {
			for _, prop := range cls.Properties {
				if "$"+prop.Name == varName && prop.Type.Name != "" {
					return r.ResolveClassName(prop.Type.Name, file)
				}
			}
		}
	}

	bare := strings.TrimPrefix(varName, "$")
	varPrefix := "$" + bare

	// 3. Look for $var = new ClassName(...) and literal assignments
	tree := r.syntaxTree(lines, file)
	for i := pos.Line; i >= vs.firstLine && i >= pos.Line-200; i-- {
		if i >= len(lines) {
			continue
		}
		a, ok := vs.assignedValue(tree, i, varPrefix)
		if !ok {
			continue
		}
		typ, stop := r.assignedPlainType(tree, tree.valueOf(a))
		if typ != "" {
			return typ
		}
		if stop {
			break
		}
	}

	// 4. An inline `@var Type $var` on a statement before the read.
	if rt, ok := r.varAssertion(varName, pos, file, tree, tree.offset(textpos.Position{Line: vs.firstLine}), tree.offset(pos)); ok {
		return rt.String()
	}
	return ""
}

// thisType is the class `$this` is at pos: the class around it or, in a
// template's own code outside any class, the type a `/** @var Type $this */`
// before the read declares, as PhpStorm reads a template's (a Blade view's
// header declares it for a Livewire component's view).
func (r *Resolver) thisType(lines []string, pos textpos.Position, file *parser.FileNode) ResolvedType {
	if class := FindEnclosingClass(file, pos); class != "" {
		return ResolvedType{FQN: class}
	}
	t := r.syntaxTree(lines, file)
	declared := r.inlineVarDoc("$this", t, 0, t.offset(pos), false)
	if declared == "" {
		return ResolvedType{}
	}
	return r.declaredVarType(declared, pos, file)
}
