package symbols

import (
	"strings"

	"github.com/Tusk-PHP/parser/token"
)

// NameTaken returns the declaration that keeps sym from being renamed to name,
// given with or without a property's `$`, or nil when the name is free. A
// class-like, function or constant is looked for in sym's namespace, and a
// member in every class that would have both once sym's whole family has the
// name. Names compare as PHP compares them, so sym itself is never in the way
// of a change of case.
func (idx *Index) NameTaken(sym *Symbol, name string) *Symbol {
	if sym.Kind == KindProperty {
		name = "$" + strings.TrimPrefix(name, "$")
	}
	if sameName(sym.Kind, sym.Name, name) {
		return nil
	}
	if sym.ParentFQN != "" {
		return idx.memberTaken(sym, name)
	}
	return idx.globalTaken(sym, name)
}

func (idx *Index) globalTaken(sym *Symbol, name string) *Symbol {
	fqn := strings.TrimSuffix(sym.FQN, sym.Name) + name
	if sym.IsClassLike() && idx.IsClassAlias(fqn) {
		return &Symbol{Name: name, FQN: fqn, Kind: KindClass}
	}
	declared := idx.Definitions(fqn)
	if sym.Kind != KindConstant {
		idx.mu.RLock()
		for _, spelled := range idx.foldIndex[token.FoldName(fqn)] {
			declared = append(append(declared, idx.symbols[spelled]), idx.shadowed[spelled]...)
		}
		idx.mu.RUnlock()
	}
	for _, other := range declared {
		if sharesNames(sym.Kind, other.Kind) && other.Source != SourceGenerated {
			return other
		}
	}
	return nil
}

// memberTaken looks at the classes that have a member of member's family,
// their traits, and what those inherit. A private member is in the way only in
// its own class, which for a trait's is the class that uses the trait.
func (idx *Index) memberTaken(member *Symbol, name string) *Symbol {
	family := idx.MemberFamily(member)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	type step struct {
		class     string
		inherited bool
	}
	var queue []step
	seen := map[step]bool{}
	visit := func(s step) {
		key := step{token.FoldName(s.class), s.inherited}
		if !seen[key] {
			seen[key] = true
			queue = append(queue, s)
		}
	}
	for _, class := range idx.classesWithLocked(family) {
		visit(step{class: class})
	}
	for i := 0; i < len(queue); i++ {
		at := queue[i]
		// PHP lets a class declare a member that a PHPDoc tag or a framework
		// also gives it, so those are in the way only of one another.
		other := idx.memberInTheWayLocked(at.class, member.Kind, name, member.IsVirtual())
		if other != nil && !(at.inherited && other.Visibility == VisibilityPrivate) {
			return other
		}
		rules := idx.traitRulesLocked(at.class)
		idx.walkAncestors(at.class, func(next string, isTrait bool) {
			if !isTrait || member.Kind != KindMethod || !rules.excludes(next, name) {
				visit(step{class: next, inherited: at.inherited || !isTrait})
			}
		})
	}
	return nil
}

// classesWithLocked returns the class-likes that declare, use or inherit a
// member of family, nearest first.
func (idx *Index) classesWithLocked(family []*Symbol) []string {
	var classes []string
	seen := map[string]bool{}
	for _, member := range family {
		private := member.Visibility == VisibilityPrivate
		queue := []string{member.ParentFQN}
		for i := 0; i < len(queue); i++ {
			class := queue[i]
			key := token.FoldName(class)
			if seen[key] {
				continue
			}
			seen[key] = true
			classes = append(classes, class)
			if sym := idx.symbols[class]; private && (sym == nil || sym.Kind != KindTrait) {
				continue
			}
			idx.directSubtypesLocked(class, func(names []string) {
				for _, next := range names {
					if member.Kind != KindMethod || !idx.traitRulesLocked(next).excludes(class, member.Name) {
						queue = append(queue, next)
					}
				}
			})
		}
	}
	return classes
}

func (idx *Index) memberInTheWayLocked(owner string, kind SymbolKind, name string, virtual bool) *Symbol {
	sym := idx.symbols[owner]
	if sym == nil {
		return nil
	}
	for _, other := range sym.Children {
		if sharesNames(kind, other.Kind) && sameName(kind, other.Name, name) && (virtual || !other.IsVirtual()) {
			return other
		}
	}
	if kind == KindMethod {
		if a, method := idx.traitAliasLocked(sym, name); method != nil {
			return sym.traitRules().aliasOf(a, method)
		}
	}
	return nil
}

// sharesNames reports whether PHP keeps the names of two kinds of symbol, both
// members or neither, in one table, where each can be declared once.
func sharesNames(a, b SymbolKind) bool {
	constant := func(k SymbolKind) bool { return k == KindConstant || k == KindEnumCase }
	return a == b || a.IsClassLike() && b.IsClassLike() || constant(a) && constant(b)
}

// sameName compares two names of a kind as PHP does: a property's or a
// constant's by case, any other without.
func sameName(kind SymbolKind, a, b string) bool {
	if kind == KindProperty || kind == KindConstant || kind == KindEnumCase {
		return a == b
	}
	return token.EqualFold(a, b)
}
