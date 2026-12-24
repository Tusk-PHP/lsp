package resolve

import (
	"github.com/Tusk-PHP/parser/token"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func FunctionNames(name string, ns *parser.NamespaceNode) ([]string, bool) {
	if ns == nil {
		return nil, false
	}
	fqns := FunctionNamesIn(name, ns.Name, ns.Uses)
	return fqns, fqns != nil
}

// FunctionNamesIn lists the functions a call of name in namespace, with uses
// imported, can reach, in the order PHP tries them: the namespaced one, then
// the global one it falls back to.
func FunctionNamesIn(name, namespace string, uses []parser.UseNode) []string {
	return fallbackNames(name, namespace, uses, "function", token.EqualFold)
}

// ConstantNames lists the constants that name, written in the block ns, can
// be, in the order PHP tries them: an imported one, or else the namespaced
// one, then the global one it falls back to. true, false and null are always
// PHP's own.
func ConstantNames(name string, ns *parser.NamespaceNode) []string {
	if ns == nil {
		return nil
	}
	switch bare := token.FoldName(strings.TrimPrefix(name, "\\")); bare {
	case "true", "false", "null":
		return []string{bare}
	}
	return fallbackNames(name, ns.Name, ns.Uses, "const", func(alias, name string) bool { return alias == name })
}

// Constant is the constant that name is in the block ns, or nil.
func (r *Resolver) Constant(name string, ns *parser.NamespaceNode) *symbols.Symbol {
	for _, fqn := range ConstantNames(name, ns) {
		if sym := r.Index.LookupConstant(fqn); sym != nil {
			return sym
		}
	}
	return nil
}

// Class is the class that name, written in file's namespace with its imports,
// is, or nil. PHP looks for a class nowhere else: unlike a function or a
// constant, one of a namespace never falls back to the global one.
func (r *Resolver) Class(name string, file *parser.FileNode) *symbols.Symbol {
	return r.classLike(parser.ResolveImportedName(name, file.Namespace, file.Uses, "class"))
}

// Function is the function with the fully qualified name fqn, or nil.
func (r *Resolver) Function(fqn string) *symbols.Symbol {
	return r.Index.LookupFold(fqn, isFunction)
}

// fallbackNames lists what the name of a function or constant can reach, for
// uses of the given kind whose alias is the name by same.
func fallbackNames(name, namespace string, uses []parser.UseNode, kind string, same func(alias, name string) bool) []string {
	name = strings.TrimSpace(name)
	fullyQualified := strings.HasPrefix(name, "\\")
	name = strings.TrimPrefix(name, "\\")
	if name == "" {
		return nil
	}
	if fullyQualified {
		return []string{name}
	}
	if strings.Contains(name, "\\") {
		return []string{parser.ResolveImportedName(name, namespace, uses, "class")}
	}
	for _, u := range uses {
		if u.Kind == kind && same(u.Alias, name) {
			return []string{u.FullName}
		}
	}
	if namespace == "" {
		return []string{name}
	}
	return []string{namespace + "\\" + name, name}
}

// CalledFunctionFQN is the function a call of name runs: the first of
// FunctionNamesIn the index has, else the last, which PHP falls back to and
// which may be defined where the index doesn't reach.
func CalledFunctionFQN(index *symbols.Index, name, namespace string, uses []parser.UseNode) string {
	fqns := FunctionNamesIn(name, namespace, uses)
	for _, fqn := range fqns {
		if fn := index.LookupFold(fqn, isFunction); fn != nil {
			return fn.FQN
		}
	}
	if len(fqns) == 0 {
		return ""
	}
	return fqns[len(fqns)-1]
}

func (r *Resolver) CalledFunction(name string, ns *parser.NamespaceNode) *symbols.Symbol {
	fqns, _ := FunctionNames(name, ns)
	for _, fqn := range fqns {
		if fn := r.Index.LookupFold(fqn, isFunction); fn != nil {
			return fn
		}
	}
	return nil
}

func (r *Resolver) typedFunction(name string, file *parser.FileNode, ns *parser.NamespaceNode) *symbols.Symbol {
	fqns, _ := FunctionNames(name, ns)
	for _, fqn := range fqns {
		if fn := r.Index.LookupFold(fqn, isFunction); fn != nil {
			return fn
		}
		for i := range file.Functions {
			if token.EqualFold(file.Functions[i].FullName, fqn) {
				return symbols.FunctionSymbol("", &file.Functions[i])
			}
		}
	}
	return nil
}

func isFunction(sym *symbols.Symbol) bool {
	return sym.Kind == symbols.KindFunction
}
