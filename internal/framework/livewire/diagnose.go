package livewire

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

const (
	formClass       = `Livewire\Form`
	lockedAttribute = `Livewire\Attributes\Locked`
)

// Codes are the codes of the findings Diagnose returns. Each needs the
// component and all it inherits, or every component there is, so none is
// right until the project is indexed.
var Codes = []rule.Code{rule.InvalidWireAction, rule.InvalidWireModel, rule.UnknownComponent}

// Diagnose reports the components a view names that don't exist, the actions
// that call a method its own component doesn't have or doesn't let the page
// call, and the `wire:model`s of a property the page can't change. It says
// nothing about the last two unless the view is surely one component's, and
// all of that component can be read.
func (v *Views) Diagnose(uri, src string) []blade.Diagnostic {
	if v == nil {
		return nil
	}
	d := diagnosis{Views: v, src: src}
	if v.Sources != nil && (strings.Contains(src, "<"+tagPrefix) || strings.Contains(src, "@livewire")) {
		if s := v.Sources(); v.namesComplete(s) {
			d.nodes = v.nodes(src)
			d.found = v.missingComponents(s, src, d.nodes)
		}
	}
	if strings.Contains(src, "wire:") {
		if class, only := v.Component(uri); only && v.known(class, Component) {
			if d.nodes == nil {
				d.nodes = v.nodes(src)
			}
			d.class = class
			d.wire()
		}
	}
	slices.SortStableFunc(d.found, func(a, b blade.Diagnostic) int { return a.Span.Start - b.Span.Start })
	return d.found
}

// wire checks the `wire:` attributes against the view's component.
func (d *diagnosis) wire() {
	src := d.src
	type action struct {
		value blade.Span
		in    *enclosing
	}
	var actions []action
	d.scope = newAlpineScope(d.nodes)
	var in openTags
	m := markup{src: src, nodes: d.nodes, onTag: func(name blade.Span, event tagEvent, _ int) { in.tag(src[name.Start:name.End], event) }}
	m.read(len(src), func(a attribute) bool {
		if !a.hasValue || !a.closed {
			return true
		}
		name := src[a.name.Start:a.name.End]
		if d.scope.add(src, a, d.nodes) {
			return true
		}
		lang, ok := attributeLanguage(src, a)
		if !ok {
			return true
		}
		switch directive, _ := directiveOf(name); {
		case lang == pathLanguage:
			d.model(readPath(src, a.value, d.nodes))
		case events[directive]:
			actions = append(actions, action{a.value, in.top})
		}
		return true
	})
	if !d.scope.unknown && !d.declares(d.class, Component, "__call") {
		for _, a := range actions {
			for _, called := range d.calls(a.value) {
				d.action(called, a.in)
			}
		}
	}
}

type diagnosis struct {
	*Views
	src   string
	nodes []blade.Node
	class string
	found []blade.Diagnostic
	scope *alpineScope
	// templates are the scopes of the Blade components read, by tag.
	templates map[string]*alpineScope
}

func (d *diagnosis) report(code rule.Code, span blade.Span, format string, args ...any) {
	d.found = append(d.found, blade.Diagnostic{
		Problem:  blade.Problem{Span: span, Message: fmt.Sprintf(format, args...)},
		Code:     code,
		Severity: rule.SeverityWarning,
	})
}

// calls returns the names an action calls, when it is nothing more than
// calls: `save(1), close`. Any other JavaScript may declare names of its own.
func (d *diagnosis) calls(value blade.Span) []blade.Span {
	toks, whole := tokens(d.src, value, d.nodes)
	if !whole {
		return nil
	}
	var names []blade.Span
	for i := 0; i < len(toks); i++ {
		if toks[i].kind != tokName {
			return nil
		}
		names = append(names, toks[i].span)
		i++
		if i < len(toks) && toks[i].punct == '(' {
			for depth := 0; i < len(toks); i++ {
				switch toks[i].punct {
				case '(', '[', '{':
					depth++
				case ')', ']', '}':
					depth--
				}
				if depth == 0 {
					break
				}
			}
			if i == len(toks) {
				return nil // not closed
			}
			i++
		}
		if i < len(toks) && toks[i].punct != ',' && toks[i].punct != ';' {
			return nil
		}
	}
	return names
}

func (d *diagnosis) action(at blade.Span, in *enclosing) {
	name := d.src[at.Start:at.End]
	if strings.Contains(name, "$") || strings.HasPrefix(name, "__") || magicNamed(name) != nil || notMembers[name] || keywords[name] {
		return
	}
	var method *symbols.Symbol
	for _, m := range d.Index.ClassMembersNamed(d.class, name) {
		if m.Kind != symbols.KindMethod {
			return // a property, read for nothing
		}
		if method == nil {
			method = m
		}
	}
	if method != nil && isPublic(method) && !method.IsStatic() || d.fromAlpine(name, in) {
		return
	}
	switch {
	case method == nil:
		d.report(rule.InvalidWireAction, at, "Method `%s` not found on %s", name, owner("Livewire component", d.class))
	case !isPublic(method):
		d.report(rule.InvalidWireAction, at, "Method `%s` is %s, so a view can't call it", member(d.class, method), visibility(method))
	default:
		d.report(rule.InvalidWireAction, at, "Method `%s` is static, so a view can't call it", member(d.class, method))
	}
}

func (d *diagnosis) model(path []segment) {
	prop := d.bound(d.class, Component, "Livewire component", path[0])
	if prop == nil || len(path) < 2 {
		return
	}
	typ := d.Resolver().MemberTypeForCall(prop, nil, d.class, nil, nil)
	if classes := typ.ClassNames(); len(classes) == 1 && len(typ.Parts()) == 1 && d.known(classes[0], formClass) {
		d.bound(classes[0], formClass, "Livewire form", path[1])
	}
}

// bound checks one name of a `wire:model` against the class it's a property
// of, and returns the property if nothing is wrong with it.
func (d *diagnosis) bound(class, base, kind string, s segment) *symbols.Symbol {
	if !s.identifier() || d.declares(class, base, "__get") || d.declares(class, base, "__set") {
		return nil
	}
	var prop *symbols.Symbol
	for _, m := range d.Index.ClassMembersNamed(class, s.name) {
		if m.Kind == symbols.KindProperty {
			prop = m
			break
		}
	}
	switch {
	case prop == nil:
		d.report(rule.InvalidWireModel, s.span, "Property `$%s` not found on %s", s.name, owner(kind, class))
	case prop.IsVirtual():
	case !isPublic(prop):
		d.report(rule.InvalidWireModel, s.span, "Property `%s` is %s, so a view can't bind it", member(class, prop), visibility(prop))
	case prop.IsStatic():
		d.report(rule.InvalidWireModel, s.span, "Property `%s` is static, so a view can't bind it", member(class, prop))
	case prop.Attribute(lockedAttribute) != nil:
		d.report(rule.InvalidWireModel, s.span, "Property `%s` is `#[Locked]`, so a view can't change it", member(class, prop))
	default:
		return prop
	}
	return nil
}

// owner names a class in a message. A single-file component's has no name.
func owner(kind, class string) string {
	if strings.Contains(class, parser.AnonymousClassName) {
		return "this view's " + kind
	}
	return kind + " `" + class + "`"
}

func member(class string, m *symbols.Symbol) string {
	if strings.Contains(class, parser.AnonymousClassName) {
		return m.Name
	}
	return class + "::" + m.Name
}

func visibility(m *symbols.Symbol) string {
	if m.Visibility == symbols.VisibilityPrivate {
		return "private"
	}
	return "protected"
}

// known reports whether class is the class an object of it has, and all it
// inherits up to base is indexed: its parents, and the traits of each.
func (v *Views) known(class, base string) bool {
	sym := v.Index.Lookup(class)
	if sym == nil || sym.IsAbstract() || sym.Flags&symbols.FlagConditional != 0 || len(v.Index.GetDescendants(class)) > 0 {
		return false
	}
	chain := v.Index.GetInheritanceChain(class)
	end := slices.IndexFunc(chain, func(parent string) bool { return token.EqualFold(parent, base) })
	if end < 0 {
		return false
	}
	pending := append([]string{class}, chain[:end+1]...)
	seen := map[string]bool{}
	for len(pending) > 0 {
		fqn := pending[0]
		pending = pending[1:]
		if seen[fqn] {
			continue
		}
		seen[fqn] = true
		if v.Index.Lookup(fqn) == nil {
			return false
		}
		if !token.EqualFold(fqn, base) {
			pending = append(pending, v.Index.TraitsOf(fqn)...)
		}
	}
	return true
}

// declares reports whether a class has a method of its own, not base's.
func (v *Views) declares(class, base, method string) bool {
	return slices.ContainsFunc(v.Index.ClassMembersNamed(class, method), func(m *symbols.Symbol) bool {
		return m.Kind == symbols.KindMethod && !v.inherited(base, m)
	})
}
