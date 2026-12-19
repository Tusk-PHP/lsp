package laravel

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Filament injects a closure's parameters by name (EvaluatesClosures), so a
// closure passed to a form field, table column or action often declares
// `$record` or `$get` without a type.
const (
	filamentEvaluatesClosures = `Filament\Support\Concerns\EvaluatesClosures`
	filamentResource          = `Filament\Resources\Resource`
	filamentRelationManager   = `Filament\Resources\RelationManagers\RelationManager`
	filamentResourcePage      = `Filament\Resources\Pages\Page`
)

// filamentGet and filamentSet are the classes of $get and $set: Filament 4
// and 5 first, then 3.
var (
	filamentGet = []string{`Filament\Schemas\Components\Utilities\Get`, `Filament\Forms\Get`}
	filamentSet = []string{`Filament\Schemas\Components\Utilities\Set`, `Filament\Forms\Set`}
	// filamentComponents are the schema components' base classes, whose
	// closures get the component as $component.
	filamentComponents = []string{`Filament\Schemas\Components\Component`, `Filament\Forms\Components\Component`, `Filament\Infolists\Components\Component`}
	// filamentBoolFields are the fields whose state is always a bool.
	filamentBoolFields = []string{`Filament\Forms\Components\Toggle`, `Filament\Forms\Components\Checkbox`}
)

// FilamentClosureParam types a parameter Filament injects into a closure
// passed to one of its own classes, when the closure doesn't declare its
// type: $get and $set, $record as the model of the resource or relation
// manager the closure is written for, $livewire as the page or relation
// manager it's written in, $component as the component, and $state of a
// toggle or checkbox. Anything it can't be sure of stays untyped.
func FilamentClosureParam(r *resolve.Resolver, site resolve.ClosureParamSite) resolve.ResolvedType {
	idx := r.Index
	receiver := site.Receiver.FQN
	if receiver == "" || !idx.IsSubtypeOf(receiver, filamentEvaluatesClosures) {
		return resolve.ResolvedType{}
	}
	switch site.Name {
	case "get", "schemaGet":
		return firstIndexed(idx, filamentGet)
	case "set", "schemaSet":
		return firstIndexed(idx, filamentSet)
	case "record":
		if model := filamentModel(idx, site.Class); model != "" {
			return resolve.ResolvedType{FQN: model}
		}
	case "livewire":
		if site.Class != "" && idx.IsSubtypeOf(site.Class, livewireComponent) {
			return resolve.ResolvedType{FQN: site.Class}
		}
	case "component":
		if subtypeOfAny(idx, receiver, filamentComponents) {
			return resolve.ResolvedType{FQN: receiver}
		}
	case "state":
		if subtypeOfAny(idx, receiver, filamentBoolFields) {
			return resolve.ResolvedType{FQN: "bool"}
		}
	}
	return resolve.ResolvedType{}
}

// filamentModel is the model the code in class works on: a resource's
// $model, a resource page's resource's, a relation manager's related model,
// or, for a class of its own such as a resource's table or form (Filament
// 4's Tables\CustomersTable), the model of the resource it sits under.
func filamentModel(idx *symbols.Index, class string) string {
	if class == "" {
		return ""
	}
	switch {
	case idx.IsSubtypeOf(class, filamentResource):
		return resourceModel(idx, class)
	case idx.IsSubtypeOf(class, filamentRelationManager):
		relationship, ok := parser.StringLiteral(staticPropertyValue(idx, class, "$relationship"))
		if !ok || relationship == "" {
			return ""
		}
		if owner := resourceModel(idx, resourceAbove(idx, class)); owner != "" {
			return RelatedModel(idx, owner, relationship)
		}
		return ""
	case idx.IsSubtypeOf(class, filamentResourcePage):
		if model := resourceModel(idx, staticClassProperty(idx, class, "$resource")); model != "" {
			return model
		}
	}
	return resourceModel(idx, resourceAbove(idx, class))
}

// resourceModel is the $model of resource, or "" when resource isn't a
// Filament resource.
func resourceModel(idx *symbols.Index, resource string) string {
	if resource == "" || !idx.IsSubtypeOf(resource, filamentResource) {
		return ""
	}
	return staticClassProperty(idx, resource, "$model")
}

// resourceAbove is the resource class sits under: the one resource in the
// namespace above class's, or two above, or that namespace itself when it
// is a resource (Filament 3's CustomerResource\RelationManagers).
func resourceAbove(idx *symbols.Index, class string) string {
	ns := namespaceOf(class)
	for range 2 {
		ns = namespaceOf(ns)
		if ns == "" {
			return ""
		}
		if sym := idx.Lookup(ns); sym != nil && sym.Kind == symbols.KindClass && idx.IsSubtypeOf(ns, filamentResource) {
			return ns
		}
		found := ""
		for _, sym := range idx.GetNamespaceMembers(ns) {
			if sym.Kind != symbols.KindClass || sym.IsAbstract() || !idx.IsSubtypeOf(sym.FQN, filamentResource) {
				continue
			}
			if found != "" {
				return "" // two resources: can't tell which
			}
			found = sym.FQN
		}
		if found != "" {
			return found
		}
	}
	return ""
}

// staticClassProperty is the class a static property of class names with
// `X::class`, declared on class or inherited, or "".
func staticClassProperty(idx *symbols.Index, class, name string) string {
	prop := staticProperty(idx, class, name)
	if prop == nil {
		return ""
	}
	short, ok := strings.CutSuffix(strings.TrimSpace(prop.Value()), "::class")
	if !ok || short == "" || token.EqualFold(short, "self") || token.EqualFold(short, "static") || token.EqualFold(short, "parent") {
		return ""
	}
	source := idx.GetFileSource(prop.URI)
	if source == "" {
		return ""
	}
	_, file, ok := idx.IndexedParse(prop.URI, source)
	if !ok {
		file = parser.ParseFile(source, token.Latest)
	}
	ns := file.NamespaceAt(prop.Range.Start.Line, prop.Range.Start.Character)
	if ns == nil {
		return strings.TrimPrefix(short, `\`)
	}
	return ns.ResolveClassName(short)
}

func staticPropertyValue(idx *symbols.Index, class, name string) string {
	if prop := staticProperty(idx, class, name); prop != nil {
		return strings.TrimSpace(prop.Value())
	}
	return ""
}

// staticProperty finds a static property on class or the nearest ancestor
// that declares it with a value.
func staticProperty(idx *symbols.Index, class, name string) *symbols.Symbol {
	for _, fqn := range append([]string{class}, idx.GetInheritanceChain(class)...) {
		for _, m := range idx.GetClassMembers(fqn) {
			if m.Kind == symbols.KindProperty && m.IsStatic() && m.Name == name && m.ParentFQN == fqn && m.Value() != "" && m.Value() != "null" {
				return m
			}
		}
	}
	return nil
}

func namespaceOf(fqn string) string {
	if i := strings.LastIndexByte(fqn, '\\'); i >= 0 {
		return fqn[:i]
	}
	return ""
}

func firstIndexed(idx *symbols.Index, classes []string) resolve.ResolvedType {
	for _, c := range classes {
		if idx.Lookup(c) != nil {
			return resolve.ResolvedType{FQN: c}
		}
	}
	return resolve.ResolvedType{}
}

func subtypeOfAny(idx *symbols.Index, class string, parents []string) bool {
	for _, p := range parents {
		if idx.IsSubtypeOf(class, p) {
			return true
		}
	}
	return false
}
