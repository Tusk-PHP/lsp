package laravel

import (
	"slices"

	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Components returns every Livewire component the view at uri is rendered by,
// as its own view or as part of it.
func (t *ViewTypes) Components(uri string) []*symbols.Symbol {
	if t == nil || t.Data == nil {
		return nil
	}
	return t.componentsOf(t.Data.origins(uri, ""))
}

// Given returns the components whose property of this name, without `$`, may be
// the variable a view reads. passed is set when other code gives the view one
// of that name too: what renders it or includes it, a composer, or a
// component's own with().
func (t *ViewTypes) Given(uri, name string) (components []*symbols.Symbol, passed bool) {
	if t == nil || t.Data == nil {
		return nil, false
	}
	o := t.Data.origins(uri, name)
	passed = o.passed
	components = slices.DeleteFunc(t.componentsOf(o), func(class *symbols.Symbol) bool {
		given := slices.ContainsFunc(livewire.WithData(t.source(class.URI), class.FQN), func(d livewire.Passed) bool { return d.Name == name })
		passed = passed || given
		return given
	})
	return components, passed
}

func (t *ViewTypes) componentsOf(o viewOrigins) []*symbols.Symbol {
	var found []*symbols.Symbol
	add := func(class *symbols.Symbol) {
		if class != nil && !slices.ContainsFunc(found, func(c *symbols.Symbol) bool { return c.FQN == class.FQN && c.URI == class.URI }) {
			found = append(found, class)
		}
	}
	for _, uri := range o.views {
		add(livewire.ViewComponentClass(t.Index, uri))
	}
	for _, fqn := range o.classes {
		if !livewire.IsComponent(t.Index, fqn) {
			continue
		}
		add(t.Index.Lookup(fqn))
		// Those that inherit its render() render the view as well.
		for _, class := range t.Index.GetDescendants(fqn) {
			if m := t.Index.ClassMembersNamed(class.FQN, "render"); len(m) > 0 && m[0].ParentFQN == fqn {
				add(class)
			}
		}
	}
	return found
}
