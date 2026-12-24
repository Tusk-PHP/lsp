package symbols

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// ClassAlias is a class_alias() call: Name is another name for the class
// Target, which is "" when the call doesn't write it out.
type ClassAlias struct {
	Name, Target, URI string
	// Range is the last segment of Target's name in the string that gives it,
	// and empty when no string does.
	Range textpos.Range
}

// classAliases keeps the aliases the indexed files declare. The class an alias
// stands for is looked for when it is asked for, never kept: the file that
// declares it may be indexed later, edited or removed.
type classAliases struct {
	byName   map[string][]ClassAlias // by the alias, lowercase
	byTarget map[string][]ClassAlias // by the class, lowercase
	byFile   map[string][]ClassAlias
}

func fileClassAliases(uri string, file *parser.FileNode) []ClassAlias {
	if len(file.ClassAliases) == 0 {
		return nil
	}
	aliases := make([]ClassAlias, len(file.ClassAliases))
	for i, a := range file.ClassAliases {
		aliases[i] = ClassAlias{Name: a.Name, Target: a.Target, URI: uri}
		if a.Literal {
			aliases[i].Range = symRange(a.StartLine, a.StartCol, len(shortName(a.Target)))
		}
	}
	return aliases
}

func (c *classAliases) add(uri string, aliases []ClassAlias) {
	if len(aliases) == 0 {
		return
	}
	if c.byName == nil {
		c.byName, c.byTarget, c.byFile = map[string][]ClassAlias{}, map[string][]ClassAlias{}, map[string][]ClassAlias{}
	}
	c.byFile[uri] = aliases
	for _, a := range aliases {
		name := token.FoldName(a.Name)
		c.byName[name] = append(c.byName[name], a)
		if a.Target != "" {
			target := token.FoldName(a.Target)
			c.byTarget[target] = append(c.byTarget[target], a)
		}
	}
}

func (c *classAliases) remove(uri string) {
	for _, a := range c.byFile[uri] {
		dropAliasesOf(uri, c.byName, token.FoldName(a.Name))
		dropAliasesOf(uri, c.byTarget, token.FoldName(a.Target))
	}
	delete(c.byFile, uri)
}

func dropAliasesOf(uri string, from map[string][]ClassAlias, key string) {
	if kept := slices.DeleteFunc(from[key], func(a ClassAlias) bool { return a.URI == uri }); len(kept) > 0 {
		from[key] = kept
	} else {
		delete(from, key)
	}
}

func (c *classAliases) named(name string) []ClassAlias {
	if len(c.byName) == 0 {
		return nil
	}
	var buf [64]byte
	return c.byName[string(token.FoldKey(&buf, name))]
}

// aliasedClassLocked is the class that fqn is an alias of, through other
// aliases too, or nil. A class declared as fqn wins over the alias, and an
// alias that calls in different branches give to different known classes stands
// for none of them: which one the code runs with can't be told.
func (idx *Index) aliasedClassLocked(fqn string) *Symbol {
	aliases := idx.classAliases.named(fqn)
	if len(aliases) == 0 || idx.classLikeFoldLocked(fqn) {
		return nil
	}
	var class *Symbol
	seen := map[string]bool{"": true, token.FoldName(fqn): true}
	for queue := slices.Clip(aliases); len(queue) > 0; queue = queue[1:] {
		target := token.FoldName(queue[0].Target)
		if seen[target] {
			continue
		}
		seen[target] = true
		found := idx.classLikeLocked(queue[0].Target)
		switch {
		case found == nil:
			queue = append(queue, idx.classAliases.byName[target]...)
		case class != nil:
			return nil
		default:
			class = found
		}
	}
	return class
}

// lookupAliasedLocked finds the class, or the member of one, that fqn names
// through an alias written exactly so.
func (idx *Index) lookupAliasedLocked(fqn string) *Symbol {
	if len(idx.classAliases.byName) == 0 {
		return nil
	}
	name, member, ofMember := strings.Cut(fqn, "::")
	if !slices.ContainsFunc(idx.classAliases.named(name), func(a ClassAlias) bool { return a.Name == name }) {
		return nil
	}
	class := idx.aliasedClassLocked(name)
	if class == nil || !ofMember {
		return class
	}
	return idx.symbolLocked(class.FQN + "::" + member)
}

func (idx *Index) classNameLocked(fqn string) string {
	if len(idx.classAliases.byName) == 0 || idx.symbolLocked(fqn).IsClassLike() {
		return fqn
	}
	if class := idx.aliasedClassLocked(fqn); class != nil {
		return class.FQN
	}
	return fqn
}

// namesLocked are the names of the class fqn: its own, then its aliases.
func (idx *Index) namesLocked(fqn string) []string {
	class := idx.classNameLocked(fqn)
	names := []string{class}
	if len(idx.classAliases.byTarget) == 0 {
		return names
	}
	for i := 0; i < len(names); i++ {
		for _, a := range idx.classAliases.byTarget[token.FoldName(names[i])] {
			if !slices.Contains(names, a.Name) && idx.classNameLocked(a.Name) == class {
				names = append(names, a.Name)
			}
		}
	}
	return names
}

// ClassName is the name of the class that fqn, a class's name or an alias of
// it, stands for, and fqn itself when no known class has it.
func (idx *Index) ClassName(fqn string) string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.classNameLocked(fqn)
}

// IsClassAlias reports whether a class_alias() call declares fqn and no class
// does. The class it stands for may be unknown.
func (idx *Index) IsClassAlias(fqn string) bool {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.classAliases.named(fqn)) > 0 && !idx.classLikeFoldLocked(fqn)
}

// ClassAliases returns the calls that give the class fqn, or one it is an
// alias of, another name: its own aliases first, then the aliases of those.
func (idx *Index) ClassAliases(fqn string) []ClassAlias {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if len(idx.classAliases.byTarget) == 0 {
		return nil
	}
	var aliases []ClassAlias
	names := idx.namesLocked(fqn)
	for _, name := range names {
		for _, a := range idx.classAliases.byTarget[token.FoldName(name)] {
			if slices.Contains(names, a.Name) {
				aliases = append(aliases, a)
			}
		}
	}
	return aliases
}

// aliasSymbolsLocked returns the classes the aliases match accepts stand for,
// each under the alias's name. It goes through every alias, of which a project
// has a few hundred at most.
func (idx *Index) aliasSymbolsLocked(match func(fqn string) bool) []*Symbol {
	var out []*Symbol
	for _, aliases := range idx.classAliases.byName {
		fqn := aliases[0].Name
		if !match(fqn) {
			continue
		}
		if class := idx.aliasedClassLocked(fqn); class != nil {
			named := *class
			named.Name, named.FQN = shortName(fqn), fqn
			out = append(out, &named)
		}
	}
	slices.SortFunc(out, func(a, b *Symbol) int { return strings.Compare(a.FQN, b.FQN) })
	return out
}
