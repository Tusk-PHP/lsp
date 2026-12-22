package scope

import (
	"slices"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// UnboundVariable is a variable the source reads, or passes to a call that
// may set it, where no binding of its name is visible.
type UnboundVariable struct {
	Name string
	At   textpos.Range
}

// WouldMerge reports whether renaming binding, with the captures that share
// it, to newName (with its `$`) would make it one variable with another that
// is used under that name, or put one of them out of the other's reach: the
// scopes that see one of the two would see the other instead.
func (d *Document) WouldMerge(binding *Binding, newName string) bool {
	if binding.Name == newName {
		return false
	}
	root := binding.root()
	renamed := d.reachOf(d.usesOf(func(b *Binding) bool { return b.root() == root }))
	uses := d.usesOf(func(b *Binding) bool { return b.Name == newName })
	for _, v := range d.Unbound {
		if v.Name == newName {
			uses = append(uses, variableUse{scope: d.scopeHolding(v.At)})
		}
	}
	for _, existing := range d.reachOf(uses) {
		for _, path := range renamed {
			if slices.Contains(path, existing[len(existing)-1]) || slices.Contains(existing, path[len(path)-1]) {
				return true
			}
		}
	}
	return false
}

// variableUse is a scope that uses a variable. It binds the variable when it
// has its own, rather than an enclosing scope's.
type variableUse struct {
	scope *Scope
	binds bool
}

func (d *Document) usesOf(match func(*Binding) bool) []variableUse {
	var uses []variableUse
	for _, b := range d.Bindings {
		if !match(b) {
			continue
		}
		captured := b.Kind == BindingClosureUse
		uses = append(uses, variableUse{scope: b.Scope, binds: !captured || !b.Scope.sharesParent()})
		if captured {
			uses = append(uses, variableUse{scope: b.Scope.Parent})
		}
		for _, at := range slices.Concat(b.References, b.Writes) {
			uses = append(uses, variableUse{scope: d.scopeHolding(at)})
		}
	}
	return uses
}

// reachOf returns, for each use of one variable, the scopes PHP looks
// through to find it: the one it's used in, then those around it while they
// are arrow functions without their own, ending in the scope that has it.
func (d *Document) reachOf(uses []variableUse) [][]*Scope {
	bound := map[*Scope]bool{}
	for _, use := range uses {
		if use.binds {
			bound[use.scope] = true
		}
	}
	paths := make([][]*Scope, len(uses))
	for i, use := range uses {
		s := use.scope
		paths[i] = []*Scope{s}
		for !bound[s] && s.sharesParent() {
			s = s.Parent
			paths[i] = append(paths[i], s)
		}
	}
	return paths
}

// sharesParent reports whether s is an arrow function, which reads the
// variables around it.
func (s *Scope) sharesParent() bool {
	return s.Kind == ScopeClosure && s.ExprBody
}

// scopeHolding returns the innermost scope that at is wholly inside: unlike
// ScopeAt, never one that ends where at starts.
func (d *Document) scopeHolding(at textpos.Range) *Scope {
	best := d.root
	for _, scope := range d.Scopes {
		if scopeContains(scope.Range, at) && scopeContains(best.Range, scope.Range) {
			best = scope
		}
	}
	return best
}
