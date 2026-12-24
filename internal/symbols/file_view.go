package symbols

import "strings"

// In is the index as the file at uri sees it: a class the file declares is
// its own declaration there, even when the index chose another file's for the
// name. It is idx itself for a file with no such class, so nearly always.
// A view is for one request: it doesn't follow later changes of the file.
func (idx *Index) In(uri string) *Index {
	if idx == nil {
		return nil
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if len(idx.shadowed) == 0 {
		return idx
	}
	var own map[string]*Symbol
	for _, sym := range idx.fileSymbols[uri] {
		if !sym.IsClassLike() {
			continue
		}
		if chosen := idx.symbols[sym.FQN]; chosen == nil || chosen.URI == uri || len(idx.shadowed[sym.FQN]) == 0 {
			continue
		}
		if own == nil {
			own = make(map[string]*Symbol)
		}
		own[sym.FQN] = sym
		for _, child := range sym.Children {
			own[child.FQN] = child
		}
	}
	if own == nil {
		return idx
	}
	return &Index{store: idx.store, own: own, file: uri, members: &memberTables{}}
}

// File is the URI of the file idx is the view of, or "" when it is the whole
// index's.
func (idx *Index) File() string {
	return idx.file
}

// symbolLocked is the symbol fqn names, in the file's view if idx is one.
func (idx *Index) symbolLocked(fqn string) *Symbol {
	if idx.own != nil {
		if sym := idx.own[fqn]; sym != nil {
			return sym
		}
		if class, _, member := strings.Cut(fqn, "::"); member && idx.own[class] != nil {
			return nil
		}
	}
	return idx.symbols[fqn]
}

func (idx *Index) parentLocked(fqn string) string {
	if sym := idx.own[fqn]; sym != nil {
		return sym.Extends()
	}
	return idx.inheritanceMap[fqn]
}

func (idx *Index) interfacesLocked(fqn string) []string {
	if sym := idx.own[fqn]; sym != nil {
		return sym.Implements()
	}
	return idx.implementsMap[fqn]
}

func (idx *Index) traitsLocked(fqn string) []string {
	if sym := idx.own[fqn]; sym != nil {
		return sym.Traits()
	}
	return idx.traitMap[fqn]
}
