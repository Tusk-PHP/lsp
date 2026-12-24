package symbols

import (
	"slices"
	"testing"
)

// overwrite changes everything a caller can reach through a slice it was
// given: its elements, and the room an append would write to.
func overwrite[T any](s []T) {
	clear(s[:cap(s)])
}

func TestChangingAReturnedSliceLeavesTheIndexAlone(t *testing.T) {
	idx := NewIndex()
	const uri = "file:///app/shapes.php"
	idx.IndexFile(uri, `<?php
namespace App;
interface Shape { public function area(); }
interface Solid extends Shape {}
trait Named { public function name() {} }
trait Labelled { use Named; }
abstract class Base implements Shape { use Labelled; public function area() {} }
class Box extends Base implements Solid, \Countable { public $side; public function area() {} public function count(): int { return 0; } }
class Crate extends Box {}
class Ball extends Base {}
`)
	idx.IndexFile("file:///app/other.php", "<?php\nnamespace App;\nclass Box {}\n")
	idx.AddTemplateFile("file:///app/view.blade.php")
	idx.SetCallForwards(map[string][]string{`App\Box`: {`\App\Base<static>`}})
	idx.SetScopeConventions(map[string]ScopeConvention{`App\Box`: {MacroTraits: []string{`App\Named`}}})

	names := map[string]func() []string{
		"CallForwards":             func() []string { return idx.CallForwards(`App\Box`) },
		"DirectSubtypes":           func() []string { return idx.DirectSubtypes(`App\Shape`) },
		"DirectSupertypes":         func() []string { return idx.DirectSupertypes(`App\Crate`) },
		"FilesUnder":               func() []string { return idx.FilesUnder("/app") },
		"GetAllFileURIs":           idx.GetAllFileURIs,
		"GetImplementedInterfaces": func() []string { return idx.GetImplementedInterfaces(`App\Base`) },
		"GetInheritanceChain":      func() []string { return idx.GetInheritanceChain(`App\Crate`) },
		"Implementations":          func() []string { return idx.Implementations(`App\Shape`) },
		"ScopeConventionOf": func() []string {
			conv, _ := idx.ScopeConventionOf(`App\Box`)
			return conv.MacroTraits
		},
		"SearchByFQNPrefix namespaces": func() []string {
			_, namespaces := idx.SearchByFQNPrefix("Ap")
			return namespaces
		},
		"Subclasses":       func() []string { return idx.Subclasses(`App\Base`) },
		"TemplateFileURIs": idx.TemplateFileURIs,
		"TraitsOf":         func() []string { return idx.TraitsOf(`App\Base`) },
	}
	for name, get := range names {
		t.Run(name, func(t *testing.T) { checkUnshared(t, get, func(s string) string { return s }) })
	}

	syms := map[string]func() []*Symbol{
		"ClassMembersNamed of a union": func() []*Symbol { return idx.ClassMembersNamed(`App\Box|App\Base`, "area") },
		"DefinitionMembers":            func() []*Symbol { return idx.DefinitionMembers(idx.Definitions(`App\Box`)[0]) },
		"Definitions":                  func() []*Symbol { return idx.Definitions(`App\Box`) },
		"FirstDeclaredByName":          func() []*Symbol { return idx.FirstDeclaredByName(3, SymbolKind.IsClassLike) },
		"GetClassMembers":              func() []*Symbol { return idx.GetClassMembers(`App\Base`) },
		"GetDescendants":               func() []*Symbol { return idx.GetDescendants(`App\Base`) },
		"GetFileSymbols":               func() []*Symbol { return idx.GetFileSymbols(uri) },
		"GetImplementors":              func() []*Symbol { return idx.GetImplementors(`App\Shape`) },
		"GetNamespaceMembers":          func() []*Symbol { return idx.GetNamespaceMembers("App") },
		"LookupByName":                 func() []*Symbol { return idx.LookupByName("area") },
		"MemberFamily":                 func() []*Symbol { return idx.MemberFamily(idx.Lookup(`App\Base::area`)) },
		"SearchByFQNPrefix": func() []*Symbol {
			found, _ := idx.SearchByFQNPrefix(`App\`)
			return found
		},
		"SearchByPrefix":       func() []*Symbol { return idx.SearchByPrefix("are") },
		"SymbolsWithFQNPrefix": func() []*Symbol { return idx.SymbolsWithFQNPrefix(`App\`) },
		"TraitMembers":         func() []*Symbol { return idx.TraitMembers(`App\Base`) },
		"TraitUsers":           func() []*Symbol { return idx.TraitUsers(`App\Named`) },
	}
	for name, get := range syms {
		t.Run(name, func(t *testing.T) { checkUnshared(t, get, func(s *Symbol) string { return s.FQN }) })
	}
}

func checkUnshared[T any](t *testing.T, get func() []T, name func(T) string) {
	t.Helper()
	answer := func(s []T) []string {
		out := make([]string, len(s))
		for i, v := range s {
			// A nil symbol is one the previous caller cleared.
			if any(v) != any(*new(T)) {
				out[i] = name(v)
			}
		}
		slices.Sort(out)
		return out
	}
	given := get()
	want := answer(given)
	if len(want) == 0 {
		t.Fatal("the getter answers nothing, so the test proves nothing")
	}
	overwrite(given)
	if got := answer(get()); !slices.Equal(got, want) {
		t.Errorf("after a caller changed its slice, the index answers %q, want %q", got, want)
	}
}

// ClassMembersNamed shares its cached slice, which callers only read, but an
// append to it must not write into the cache.
func TestAppendingToClassMembersNamedLeavesTheTableAlone(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///a.php", `<?php
class A { public function run() {} }
class B extends A { public function run() {} }
class C extends B { public function run() {} }
`)
	named := idx.ClassMembersNamed("C", "run")
	if len(named) != 3 {
		t.Fatalf("ClassMembersNamed lists %d methods, want 3", len(named))
	}
	first := append(named, &Symbol{Name: "first"})
	_ = append(idx.ClassMembersNamed("C", "run"), &Symbol{Name: "second"})
	if first[3].Name != "first" {
		t.Errorf("two callers' appends share memory: the first one's reads %q", first[3].Name)
	}
}
