package livewire

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// Member is a property or a method whose uses are asked for, or a parameter
// of a component's mount().
type Member struct {
	Symbol *symbols.Symbol
	// Family is every declaration of the member: where it is overridden, or
	// overrides another (see symbols.Index.MemberFamily).
	Family []*symbols.Symbol
	// Parameter is the name of a parameter of Symbol, without `$`, when that
	// is what is asked about.
	Parameter string
}

// Name is the member's name, without `$`.
func (m Member) Name() string {
	if m.Parameter != "" {
		return m.Parameter
	}
	return strings.TrimPrefix(m.Symbol.Name, "$")
}

func (m Member) is(sym *symbols.Symbol) bool {
	return sym != nil && sym.Kind == m.Symbol.Kind && slices.ContainsFunc(m.Family, func(f *symbols.Symbol) bool { return f.FQN == sym.FQN })
}

// ownedBy reports whether class can be the one that has the member. Two
// files may declare components of one name (see componentClassIn): the
// member is only that of its own file.
func (m Member) ownedBy(class *symbols.Symbol) bool {
	return !anonymous(class) || class.FQN != m.Symbol.ParentFQN || class.URI == m.Symbol.URI
}

// Use is a place that names a member other than as PHP code does.
type Use struct {
	Range textpos.Range
	// Unsure says why the place may name something else, when it may.
	Unsure string
	// write spells the member there under another name; nil writes the name.
	write func(name string) string
	// taken says why it can't have a name there, or "". It may be nil.
	taken func(name string) string
}

// Write returns the text that names the member there once it has a new name,
// given without `$`.
func (u Use) Write(name string) string {
	if u.write == nil {
		return name
	}
	return u.write(name)
}

// Taken says why the member can't have a name there, or "".
func (u Use) Taken(name string) string {
	if u.taken == nil {
		return ""
	}
	return u.taken(name)
}

// IsMember reports whether a member is one of a Livewire component or of a
// form object: of its class, or of a parent or a trait of one.
func (v *Views) IsMember(sym *symbols.Symbol) bool {
	return v != nil && sym != nil && (sym.Kind == symbols.KindProperty || sym.Kind == symbols.KindMethod) &&
		v.Index.Lookup(Component) != nil &&
		slices.ContainsFunc(v.heirs(sym.ParentFQN), v.isLivewire)
}

func (v *Views) isLivewire(class *symbols.Symbol) bool {
	return IsComponent(v.Index, class.FQN) || v.Index.IsSubtypeOf(class.FQN, formClass)
}

// NamesItsMembers reports whether a file declares a class that Livewire reads
// names of members from (see PHPUses), or a trait that may be part of one.
func (v *Views) NamesItsMembers(uri string) bool {
	return slices.ContainsFunc(v.Index.GetFileSymbols(uri), func(sym *symbols.Symbol) bool {
		return sym.Kind == symbols.KindTrait || sym.Kind == symbols.KindClass && v.isLivewire(sym)
	})
}

// Unnamed reports whether the member is of a class with no name, so only its
// file and what that component renders use it.
func (m Member) Unnamed() bool {
	return !slices.ContainsFunc(m.Family, func(f *symbols.Symbol) bool { return !parser.IsAnonymousClass(f.ParentFQN) })
}

// RendersFor reports whether the component that has the member renders a view.
func (v *Views) RendersFor(uri string, m Member) bool {
	return v.Renderers != nil && slices.ContainsFunc(v.Renderers(uri), func(class *symbols.Symbol) bool { return class.URI == m.Symbol.URI })
}

// heirs returns a class or trait, and all that have its members from it.
func (v *Views) heirs(fqn string) []*symbols.Symbol {
	class := v.Index.Lookup(fqn)
	if class == nil {
		return nil
	}
	found := []*symbols.Symbol{class}
	if class.Kind == symbols.KindTrait {
		found = append(found, v.Index.TraitUsers(fqn)...)
	}
	seen := map[string]bool{}
	var all []*symbols.Symbol
	for _, c := range found {
		for _, heir := range append([]*symbols.Symbol{c}, v.Index.GetDescendants(c.FQN)...) {
			if !seen[heir.FQN] {
				seen[heir.FQN] = true
				all = append(all, heir)
			}
		}
	}
	return all
}

// Linked is a member whose name follows another's: the method
// `updatedCount()` that Livewire calls for `$count`, or the property
// `$this->total` that a `#[Computed]` method is read as.
type Linked struct {
	Symbol *symbols.Symbol
	// before and after are how much of its name isn't the other's.
	before, after int
}

// Part is the part of a place that names the symbol which is the other's
// name.
func (l Linked) Part(at textpos.Range) textpos.Range {
	at.Start.Character += l.before
	at.End.Character -= l.after
	return at
}

// Write spells the part for a new name.
func (l Linked) Write(name string) string {
	if l.before == 0 {
		return name
	}
	return studlyPath(name)
}

// Renamed is the symbol's name, without `$`, once the other has a new one.
func (l Linked) Renamed(name string) string {
	old := strings.TrimPrefix(l.Symbol.Name, "$")
	return old[:l.before] + l.Write(name) + old[len(old)-l.after:]
}

// propertyHooks are what the methods Livewire calls for one property start
// with, before its name.
var propertyHooks = []string{"updating", "updated", "hydrate", "dehydrate"}

// Links returns the member sym is written as, and those named after it: a
// computed property's is its method. blocked says why it can't be renamed
// with all that is named after it, or is "".
func (v *Views) Links(sym *symbols.Symbol) (member *symbols.Symbol, links []Linked, blocked string) {
	if sym.Kind == symbols.KindProperty && !sym.IsVirtual() {
		return sym, v.hooks(sym), ""
	}
	method := sym
	if sym.Kind == symbols.KindProperty {
		if method = v.computing(sym); method == nil {
			return sym, nil, ""
		}
	}
	name, computed := computedName(method)
	if !computed {
		return sym, nil, ""
	}
	property := v.Index.Lookup(method.ParentFQN + "::$" + name)
	if property == nil || !property.IsVirtual() {
		// A trait's, or that of a class that isn't a component itself.
		return method, nil, "`$this->" + name + "`, which " + method.Name + "() is read as, can't be followed from here"
	}
	if method.Name == name {
		return method, []Linked{{Symbol: property}}, ""
	}
	link := Linked{Symbol: method, before: len("get"), after: len("Property")}
	if sym == method {
		return property, []Linked{link}, "it is read as `$this->" + name + "`: rename that instead"
	}
	return property, []Linked{link}, ""
}

// computing returns the method a computed property is the result of.
func (v *Views) computing(property *symbols.Symbol) *symbols.Symbol {
	for _, m := range v.Index.GetClassMembers(property.ParentFQN) {
		if m.Kind != symbols.KindMethod || m.ParentFQN != property.ParentFQN {
			continue
		}
		if name, ok := computedName(m); ok && "$"+name == property.Name {
			return m
		}
	}
	return nil
}

func (v *Views) hooks(property *symbols.Symbol) []Linked {
	if !isPublic(property) || property.IsStatic() {
		return nil
	}
	studly := studlyPath(strings.TrimPrefix(property.Name, "$"))
	var links []Linked
	for _, class := range v.heirs(property.ParentFQN) {
		if !v.isLivewire(class) {
			continue
		}
		for _, prefix := range propertyHooks {
			for _, m := range v.Index.ClassMembersNamed(class.FQN, prefix+studly) {
				if m.Kind == symbols.KindMethod && token.EqualFold(m.Name, prefix+studly) && m.Source == symbols.SourceProject &&
					!slices.ContainsFunc(links, func(l Linked) bool { return l.Symbol.FQN == m.FQN }) {
					links = append(links, Linked{Symbol: m, before: len(prefix)})
				}
			}
		}
	}
	return links
}
