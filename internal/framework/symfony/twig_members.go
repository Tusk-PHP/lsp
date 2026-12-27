package symfony

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// member finds what `.name` reads from a value of type typ, the way Twig
// does, or what `.name(…)` calls: the members it can be, one per class of a
// union, and its type. An array's item has only a type.
func (s *twigScope) member(typ resolve.ResolvedType, name string, call bool) ([]*symbols.Symbol, resolve.ResolvedType) {
	var (
		members []*symbols.Symbol
		parts   []resolve.ResolvedType
	)
	for _, part := range typ.Parts() {
		sym, class := s.classMember(part, name, call)
		if sym != nil {
			if !slices.Contains(members, sym) {
				members = append(members, sym)
			}
			parts = append(parts, s.r.MemberTypeForCall(sym, nil, class, part.Params, nil).Generalized())
		} else if !call {
			parts = append(parts, s.r.OffsetType(part, name))
		}
	}
	return members, knownType(resolve.MakeUnion(parts, false))
}

func (s *twigScope) classMember(part resolve.ResolvedType, name string, call bool) (sym *symbols.Symbol, class string) {
	for _, class := range part.ClassNames() {
		if sym := twigMember(s.types.Index, class, name, call); sym != nil {
			return sym, class
		}
	}
	return nil, ""
}

// twigGetters are what Twig puts before a name to look for a method, in the
// order it tries them.
var twigGetters = []string{"", "get", "is", "has"}

// twigMember is what `.name` reads from an object: its public property, or
// its method name(), getName(), isName() or hasName(). A call, `.name()`,
// is only ever a method.
func twigMember(index *symbols.Index, class, name string, call bool) *symbols.Symbol {
	if !call {
		for _, m := range index.ClassMembersNamed(class, name) {
			if m.Kind == symbols.KindProperty && isTwigMember(m) {
				return m
			}
		}
	}
	for _, prefix := range twigGetters {
		for _, m := range index.ClassMembersNamed(class, prefix+name) {
			if m.Kind == symbols.KindMethod && isTwigMember(m) {
				return m
			}
		}
	}
	return nil
}

func isTwigMember(m *symbols.Symbol) bool {
	return (m.Visibility == symbols.VisibilityPublic || m.Visibility == symbols.VisibilityNone) &&
		(m.Kind == symbols.KindMethod || m.Kind == symbols.KindProperty && !m.IsStatic())
}

// membersOf lists what can be read from a value of type typ, each by the
// shortest name Twig finds it under.
func (s *twigScope) membersOf(typ resolve.ResolvedType) []TwigItem {
	var items []TwigItem
	seen := map[string]bool{}
	add := func(item TwigItem) {
		if !seen[item.Name] {
			seen[item.Name] = true
			items = append(items, item)
		}
	}
	for _, part := range typ.Parts() {
		for _, field := range part.Fields {
			if isTwigVarName(field.Key) {
				add(TwigItem{Name: field.Key, Type: field.Type})
			}
		}
		for _, class := range part.ClassNames() {
			for _, m := range s.types.Index.GetClassMembers(class) {
				if item, ok := twigItem(s.types.Index, class, m); ok {
					add(item)
				}
			}
		}
	}
	return items
}

// twigItem is how a template reads a member of class. Magic methods,
// setters and methods that return nothing aren't for templates.
func twigItem(index *symbols.Index, class string, m *symbols.Symbol) (TwigItem, bool) {
	if !isTwigMember(m) {
		return TwigItem{}, false
	}
	if m.Kind == symbols.KindProperty {
		return TwigItem{Name: strings.TrimPrefix(m.Name, "$"), Symbol: m}, true
	}
	if strings.HasPrefix(m.Name, "__") || m.ReturnType.Text() == "void" || m.ReturnType.Text() == "never" || hasWordPrefix(m.Name, "set") {
		return TwigItem{}, false
	}
	if slices.ContainsFunc(m.Params, func(p symbols.ParamInfo) bool { return p.DefaultValue == "" && !p.IsVariadic }) {
		return TwigItem{Name: m.Name, Symbol: m, Call: true}, true
	}
	for _, prefix := range twigGetters[1:] {
		if !hasWordPrefix(m.Name, prefix) {
			continue
		}
		// Only when the short name is this method and not another member.
		if short := lowerFirstWord(m.Name[len(prefix):]); twigMember(index, class, short, false) == m {
			return TwigItem{Name: short, Symbol: m}, true
		}
	}
	return TwigItem{Name: m.Name, Symbol: m}, true
}

// hasWordPrefix reports whether a camelCase name starts with word and goes
// on with another one.
func hasWordPrefix(name, word string) bool {
	return len(name) > len(word) && strings.HasPrefix(name, word) && 'A' <= name[len(word)] && name[len(word)] <= 'Z'
}

// lowerFirstWord writes a PascalCase name in camelCase: Name is name,
// URLPath urlPath.
func lowerFirstWord(name string) string {
	upper := 0
	for upper < len(name) && 'A' <= name[upper] && name[upper] <= 'Z' {
		upper++
	}
	if upper > 1 && upper < len(name) {
		upper--
	}
	return strings.ToLower(name[:upper]) + name[upper:]
}
