package symbols

import (
	"slices"
	"sort"
	"strings"

	"github.com/Tusk-PHP/parser/token"
)

// SetLoadableClasses gives the names of classes the class loader can load, so
// that LoadClassesByPrefix finds one that isn't indexed yet. They are names
// only: a file that turns out not to declare its class is found out when it is
// loaded. The index keeps fqns, in another order, until it is ready.
func (idx *Index) SetLoadableClasses(fqns []string) {
	holder := idx.loader.Load()
	if holder == nil {
		return
	}
	slices.SortFunc(fqns, func(a, b string) int {
		if c := compareFold(shortName(a), shortName(b)); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	holder.loadable.Store(&fqns)
}

// LoadClassesByPrefix loads the classes whose short name starts with prefix,
// ignoring case, for a search to find them before their files are indexed: at
// most limit of them, the ones named exactly that first. Their parents aren't
// loaded. It does nothing once the index is ready.
func (idx *Index) LoadClassesByPrefix(prefix string, limit int) {
	holder := idx.loader.Load()
	if holder == nil || prefix == "" {
		return
	}
	names := holder.loadable.Load()
	if names == nil {
		return
	}
	folded := token.FoldName(prefix)
	start := sort.Search(len(*names), func(i int) bool { return compareFold(shortName((*names)[i]), folded) >= 0 })
	for _, fqn := range (*names)[start:min(start+limit, len(*names))] {
		if !hasFoldPrefix(shortName(fqn), folded) {
			return
		}
		idx.ensureLoaded(holder, fqn)
	}
}
