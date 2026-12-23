package symbols

import "github.com/Tusk-PHP/parser/token"

// MemberFamily returns the declarations that share member's name across its
// hierarchy and must keep it together: member, the members of its ancestors
// it overrides or implements, and every override or implementation below any
// of those. A private member is overridden by nothing and overrides nothing,
// so it is its own family, as is a symbol that isn't a class member.
func (idx *Index) MemberFamily(member *Symbol) []*Symbol {
	if member == nil {
		return nil
	}
	if member.ParentFQN == "" || !member.Kind.IsMember() || member.Visibility == VisibilityPrivate {
		return []*Symbol{member}
	}
	idx.ensureClass(member.ParentFQN)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	family := []*Symbol{member}
	inFamily := map[*Symbol]bool{member: true}
	add := func(sym *Symbol) bool {
		if sym == nil || inFamily[sym] || sym.Visibility == VisibilityPrivate {
			return false
		}
		inFamily[sym] = true
		family = append(family, sym)
		return true
	}
	roots := []string{member.ParentFQN}
	ancestors := []string{member.ParentFQN}
	seenUp := map[string]bool{token.FoldName(member.ParentFQN): true}
	for i := 0; i < len(ancestors); i++ {
		idx.walkAncestors(ancestors[i], func(next string, _ bool) {
			key := token.FoldName(next)
			if seenUp[key] {
				return
			}
			seenUp[key] = true
			ancestors = append(ancestors, next)
			if add(idx.familyMemberLocked(next, member)) {
				roots = append(roots, next)
			}
		})
	}
	seenDown := map[string]bool{}
	for len(roots) > 0 {
		owner := roots[0]
		roots = roots[1:]
		idx.directSubtypesLocked(owner, func(names []string) {
			for _, name := range names {
				key := token.FoldName(name)
				if seenDown[key] || member.Kind == KindMethod && idx.traitRulesLocked(name).excludes(owner, member.Name) {
					continue
				}
				seenDown[key] = true
				add(idx.familyMemberLocked(name, member))
				roots = append(roots, name)
			}
		})
	}
	return family
}

// LinkedMembers returns member and those of among that are linked to it: that
// it overrides or implements, that override or implement it, however many
// classes are between, and the same of each of those in turn. Two overrides of
// a method that isn't among them aren't linked by it.
func (idx *Index) LinkedMembers(member *Symbol, among []*Symbol) []*Symbol {
	members := []*Symbol{member}
	at := map[string]int{token.FoldName(member.ParentFQN): 0} // class → its place in members
	for _, m := range among {
		if key := token.FoldName(m.ParentFQN); m != member {
			if _, known := at[key]; !known {
				at[key] = len(members)
				members = append(members, m)
			}
		}
	}
	links := make([][]int, len(members))
	idx.mu.RLock()
	for i, m := range members {
		seen := map[string]bool{token.FoldName(m.ParentFQN): true}
		ancestors := []string{m.ParentFQN}
		for k := 0; k < len(ancestors); k++ {
			idx.walkAncestors(ancestors[k], func(next string, _ bool) {
				key := token.FoldName(next)
				if seen[key] {
					return
				}
				seen[key] = true
				ancestors = append(ancestors, next)
				if j, ok := at[key]; ok {
					links[i], links[j] = append(links[i], j), append(links[j], i)
				}
			})
		}
	}
	idx.mu.RUnlock()

	found := []int{0}
	linked := make([]bool, len(members))
	linked[0] = true
	for k := 0; k < len(found); k++ {
		for _, j := range links[found[k]] {
			if !linked[j] {
				linked[j] = true
				found = append(found, j)
			}
		}
	}
	out := make([]*Symbol, 0, len(found))
	for i, m := range members {
		if linked[i] {
			out = append(out, m)
		}
	}
	return out
}
