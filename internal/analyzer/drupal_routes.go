package analyzer

import (
	"cmp"
	"strings"

	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// SetDrupalRoutes gives definition the routes a Drupal project declares, for
// the names PHP and YAML refer to them by.
func (a *Analyzer) SetDrupalRoutes(routes *frameworkdrupal.Routes) {
	a.drupalRoutes = routes
}

// drupalRouteDefinition reports whether the string at the cursor names a
// route, and where that is declared, nil when it isn't known: a word of the
// name is never the name of something else.
func (a *Analyzer) drupalRouteDefinition(r *resolve.Resolver, ctx *sourcectx.CursorContext) (loc *protocol.Location, named bool) {
	name, ok := a.drupalRoutes.NameAt(r, a.index, ctx.File, ctx.Offset)
	if !ok {
		return nil, false
	}
	return a.drupalRouteLocation(name.Text), true
}

func (a *Analyzer) drupalRouteLocation(name string) *protocol.Location {
	route, ok := a.drupalRoutes.Find(a.index, name)
	if !ok {
		return nil
	}
	return &protocol.Location{URI: route.URI, Range: route.Range}
}

// drupalReferenceDefinition is what a value of a routing or links file
// refers to: a route, the class or method of a callable, or the form or list
// of an entity type, whose own class stands in for one it doesn't declare.
func (a *Analyzer) drupalReferenceDefinition(ref frameworkdrupal.YAMLReference) *protocol.Location {
	handler := []string{"list_builder"}
	switch ref.Kind {
	case frameworkdrupal.RouteReference:
		return a.drupalRouteLocation(ref.Text)
	case frameworkdrupal.CallableReference:
		class := a.drupalCallableClass(ref.Class)
		if class == nil || !ref.OnMethod {
			return symbolLocation(class)
		}
		return symbolLocation(resolve.NewResolver(a.index).FindAccessedMember(class.FQN, ref.Method, resolve.CallAccess))
	case frameworkdrupal.EntityFormReference:
		handler = []string{"form", ref.Method}
	}
	class, handled, ok := a.drupalPlugins.EntityType(a.index, ref.Class, handler...)
	if !ok {
		return nil
	}
	return symbolLocation(cmp.Or(a.index.Lookup(handled), a.index.Lookup(class)))
}

// drupalCallableClass is the class a callable names, itself or as a service.
func (a *Analyzer) drupalCallableClass(name string) *symbols.Symbol {
	isClass := func(sym *symbols.Symbol) bool { return sym.Kind == symbols.KindClass }
	if class := a.index.LookupFold(name, isClass); class != nil {
		return class
	}
	if a.container == nil {
		return nil
	}
	binding := a.container.ResolveDependency(name)
	if binding == nil {
		return nil
	}
	return a.index.LookupFold(strings.TrimPrefix(binding.Concrete, `\`), isClass)
}
