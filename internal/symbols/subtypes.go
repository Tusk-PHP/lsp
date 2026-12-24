package symbols

import "github.com/Tusk-PHP/parser/token"

// Walks down the type hierarchy. Each one follows the reverse maps kept up to
// date as files are indexed, re-indexed and removed (childrenMap,
// reverseImplementsMap, subInterfaceMap, traitUsersMap), so it visits only
// what is below the starting type, never every symbol or inheritance edge.
// Every walk is breadth first (nearest first, in the order the edges were
// recorded) and remembers what it has seen, so a cycle in broken code ends.

// GetDescendants returns the classes that extend baseFQN, directly or further
// down, nearest first.
func (idx *Index) GetDescendants(baseFQN string) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	baseFQN = idx.classNameLocked(baseFQN)
	return idx.symbolsForLocked(idx.subclassesLocked(baseFQN, map[string]bool{token.FoldName(baseFQN): true}))
}

// GetImplementors returns the classes and enums that implement ifaceFQN: those
// that implement it or one of its sub-interfaces, and every class below them,
// nearest first. The interfaces in between are walked, not returned.
func (idx *Index) GetImplementors(ifaceFQN string) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	ifaceFQN = idx.classNameLocked(ifaceFQN)
	seen := map[string]bool{token.FoldName(ifaceFQN): true}
	var classes []string
	ifaces := []string{ifaceFQN}
	for len(ifaces) > 0 {
		next := ifaces[0]
		ifaces = ifaces[1:]
		for _, name := range idx.namesLocked(next) {
			for _, class := range idx.reverseImplementsMap[name] {
				if key := token.FoldName(class); !seen[key] {
					seen[key] = true
					classes = append(classes, class)
				}
			}
			for _, sub := range idx.subInterfaceMap[name] {
				if key := token.FoldName(sub); !seen[key] {
					seen[key] = true
					ifaces = append(ifaces, sub)
				}
			}
		}
	}
	out := idx.symbolsForLocked(classes)
	for _, class := range classes {
		out = append(out, idx.symbolsForLocked(idx.subclassesLocked(class, seen))...)
	}
	return out
}

// TraitUsers returns the classes and enums that use traitFQN, directly or
// through another trait that uses it, nearest first. The traits in between
// are walked, not returned; classes that only inherit a user are not
// included.
func (idx *Index) TraitUsers(traitFQN string) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	traitFQN = idx.classNameLocked(traitFQN)
	seen := map[string]bool{token.FoldName(traitFQN): true}
	var out []*Symbol
	queue := []string{traitFQN}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for _, user := range idx.namedLocked(next, idx.traitUsersMap) {
			key := token.FoldName(user)
			if seen[key] {
				continue
			}
			seen[key] = true
			sym := idx.symbols[user]
			if sym == nil {
				continue
			}
			if sym.Kind == KindTrait {
				queue = append(queue, user)
				continue
			}
			out = append(out, sym)
		}
	}
	return out
}

// Subclasses returns every class that extends fqn, directly or further down,
// nearest first. Parent names match regardless of case, as in PHP.
func (idx *Index) Subclasses(fqn string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	fqn = idx.classNameLocked(fqn)
	return idx.subclassesLocked(fqn, map[string]bool{token.FoldName(fqn): true})
}

// subclassesLocked walks the parent → children map below fqn, skipping and
// adding to seen (folded names).
func (idx *Index) subclassesLocked(fqn string, seen map[string]bool) []string {
	var out []string
	queue := []string{fqn}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for _, child := range idx.namedLocked(next, idx.childrenMap) {
			key := token.FoldName(child)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, child)
			queue = append(queue, child)
		}
	}
	return out
}

// symbolsForLocked returns the indexed symbols of fqns, in order, skipping
// names with no symbol.
func (idx *Index) symbolsForLocked(fqns []string) []*Symbol {
	out := make([]*Symbol, 0, len(fqns))
	for _, fqn := range fqns {
		if sym := idx.symbols[fqn]; sym != nil {
			out = append(out, sym)
		}
	}
	return out
}

// Implementations returns every class-like below fqn: the classes that extend
// it, the interfaces that extend it, the classes that implement any of those,
// the class-likes that use it as a trait, and so on down, nearest first.
func (idx *Index) Implementations(fqn string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	fqn = idx.classNameLocked(fqn)
	var out []string
	seen := map[string]bool{token.FoldName(fqn): true}
	queue := []string{fqn}
	visit := func(names []string) {
		for _, name := range names {
			key := token.FoldName(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, name)
			queue = append(queue, name)
		}
	}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		idx.directSubtypesLocked(next, visit)
	}
	return out
}

func (idx *Index) DirectSubtypes(fqn string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	fqn = idx.classNameLocked(fqn)
	var out []string
	seen := map[string]bool{token.FoldName(fqn): true}
	idx.directSubtypesLocked(fqn, func(names []string) {
		for _, name := range names {
			if key := token.FoldName(name); !seen[key] {
				seen[key] = true
				out = append(out, name)
			}
		}
	})
	return out
}

func (idx *Index) directSubtypesLocked(fqn string, visit func([]string)) {
	if len(idx.classAliases.byTarget) == 0 {
		idx.subtypesNamingLocked(fqn, visit)
		return
	}
	for _, name := range idx.namesLocked(fqn) {
		idx.subtypesNamingLocked(name, visit)
	}
}

// subtypesNamingLocked visits the class-likes whose declarations name fqn.
func (idx *Index) subtypesNamingLocked(fqn string, visit func([]string)) {
	visit(idx.childrenMap[token.FoldName(fqn)])
	visit(idx.reverseImplementsMap[fqn])
	visit(idx.subInterfaceMap[fqn])
	visit(idx.traitUsersMap[token.FoldName(fqn)])
}

// namedLocked is what below, a map by lowercase name, holds for the class fqn
// under any of its names.
func (idx *Index) namedLocked(fqn string, below map[string][]string) []string {
	if len(idx.classAliases.byTarget) == 0 {
		return below[token.FoldName(fqn)]
	}
	var out []string
	for _, name := range idx.namesLocked(fqn) {
		out = append(out, below[token.FoldName(name)]...)
	}
	return out
}
