package symbols

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/types"
	"github.com/Tusk-PHP/parser/token"
)

func constantSymbol(uri, fqn, owner string, co *parser.ConstantNode, resolve func(string) string, uses []parser.UseNode) *Symbol {
	return &Symbol{Name: co.Name, FQN: fqn, Kind: KindConstant, URI: uri, ParentFQN: owner,
		Type: types.Share(resolve(co.Type.Name)), Visibility: VisibilityOf(co.Visibility),
		more:       moreOf(symbolMore{Value: co.Value, ValueType: types.Share(co.ValueType), Attributes: indexAttributes(co.Attributes, resolve)}),
		DocComment: qualifyDocTypes(co.DocComment, uses),
		Range:      symRange(co.StartLine, co.StartCol, len(co.Name))}
}

func addClassConstants(uri string, parent *Symbol, consts []parser.ConstantNode, resolve func(string) string, uses []parser.UseNode) {
	for i := range consts {
		parent.Children = append(parent.Children, constantSymbol(uri, parent.FQN+"::"+consts[i].Name, parent.FQN, &consts[i], resolve, uses))
	}
}

func appendGlobalConstants(decls []*Symbol, uri string, consts []parser.ConstantNode) []*Symbol {
	for start := 0; start < len(consts); {
		ns := consts[start].Namespace
		resolve := namespaceResolver(ns)
		end := start
		for ; end < len(consts) && consts[end].Namespace == ns; end++ {
			decls = append(decls, constantSymbol(uri, consts[end].FullName, "", &consts[end], resolve, ns.Uses))
		}
		start = end
	}
	return decls
}

func namespaceResolver(ns *parser.NamespaceNode) func(string) string {
	return func(name string) string {
		return resolveTypeName(name, ns.Name, ns.Uses)
	}
}

func (s *Symbol) isGlobalConstant() bool {
	return s.Kind == KindConstant && s.ParentFQN == ""
}

// LookupConstant finds a constant declared outside a class by its fully
// qualified name, the way PHP does: its own name is case-sensitive, its
// namespace isn't.
func (idx *Index) LookupConstant(fqn string) *Symbol {
	if sym := idx.lookupMatching(fqn, (*Symbol).isGlobalConstant); sym != nil {
		return sym
	}
	name := shortName(fqn)
	if name == fqn {
		return nil
	}
	for _, sym := range idx.LookupByName(name) {
		if sym.isGlobalConstant() && token.EqualFold(sym.FQN, fqn) {
			return sym
		}
	}
	return nil
}

// LookupNonConstant is Lookup for a name that can't be a constant's, such as
// a class's. A constant may have the same fully qualified name.
func (idx *Index) LookupNonConstant(fqn string) *Symbol {
	return idx.lookupMatching(fqn, func(sym *Symbol) bool { return !sym.isGlobalConstant() })
}

func (idx *Index) lookupMatching(fqn string, match func(*Symbol) bool) *Symbol {
	sym := idx.Lookup(fqn)
	if sym == nil || match(sym) {
		return sym
	}
	for _, def := range idx.Definitions(fqn) {
		if match(def) {
			return def
		}
	}
	return nil
}
