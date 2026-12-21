package container

import (
	"strconv"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// A service the container passes to a constructor may be known better than
// the parameter's declared type says: a Shopware repository is declared
// EntityRepository, and product.repository is EntityRepository of
// ProductCollection. The property the constructor promotes it to is typed
// with the service's own type, when the service comes from #[Autowire] on
// it or from the arguments the service configuration gives the class
// (serviceDefinition.args), and only when the binding has type arguments the
// declaration lacks.

// injectedProperty is resolve.Engine.InjectedProperty for a Symfony
// project.
func (ca *ContainerAnalyzer) injectedProperty(r *resolve.Resolver, property *symbols.Symbol) (resolve.ResolvedType, bool) {
	id := autowiredService(property)
	if id == "" {
		id = ca.configuredArgument(property)
	}
	if id == "" {
		return resolve.ResolvedType{}, false
	}
	binding := ca.ResolveDependency(id)
	if binding == nil || len(binding.TypeArgs) == 0 || documentsTypeArgs(property.DocComment) {
		return resolve.ResolvedType{}, false
	}
	if property.Type != "" {
		declared := resolve.ParseGenericType(property.Type)
		if len(declared.Union) > 0 || len(declared.Params) > 0 || declared.FQN == "" {
			return resolve.ResolvedType{}, false
		}
		if !token.EqualFold(declared.FQN, binding.Concrete) && !ca.index.IsSubtypeOf(binding.Concrete, declared.FQN) {
			return resolve.ResolvedType{}, false
		}
	}
	return bindingType(binding), true
}

// documentsTypeArgs reports whether a property's docblock gives it type
// arguments itself, which win over the container's.
func documentsTypeArgs(doc string) bool {
	if doc == "" || !strings.Contains(doc, "@var") {
		return false
	}
	for _, v := range parser.ParseDocBlock(doc).Vars {
		if strings.Contains(v.Type, "<") {
			return true
		}
	}
	return false
}

// autowiredService is the service #[Autowire] on a promoted property names:
// #[Autowire(service: 'id')] or #[Autowire('@id')].
func autowiredService(property *symbols.Symbol) string {
	attrs := property.Attributes()
	if len(attrs) == 0 {
		return ""
	}
	attr := property.Attribute(autowireFQN)
	if attr == nil {
		return ""
	}
	if value, ok := attr.Args.Get("service", 1); ok {
		if id, ok := parser.StringLiteral(value); ok {
			return id
		}
	}
	if value, ok := attr.Args.Get("value", 0); ok {
		if ref, ok := parser.StringLiteral(value); ok && len(ref) > 1 && ref[0] == '@' && ref[1] != '@' {
			return ref[1:]
		}
	}
	return ""
}

// configuredArgument is the service the configuration passes the
// constructor parameter of property's class named like property, by name or
// by position.
func (ca *ContainerAnalyzer) configuredArgument(property *symbols.Symbol) string {
	injections := ca.view.Load().injections
	if len(injections) == 0 || property.ParentFQN == "" {
		return ""
	}
	args, ok := injections[property.ParentFQN]
	if !ok {
		return ""
	}
	name := strings.TrimPrefix(property.Name, "$")
	if id, ok := args["$"+name]; ok {
		return id
	}
	for _, ctor := range ca.index.ClassMembersNamed(property.ParentFQN, "__construct") {
		if ctor.Kind != symbols.KindMethod {
			continue
		}
		for i, param := range ctor.Params {
			if strings.TrimPrefix(param.Name, "$") == name {
				return args[strconv.Itoa(i)]
			}
		}
		return ""
	}
	return ""
}

// indexInjections maps each class the configuration passes service
// arguments to onto them. Services of one class given different arguments
// tell nothing about the class, and are left out.
func (set *bindingSet) indexInjections() {
	for _, b := range set.bindings {
		if len(b.Arguments) == 0 || b.Concrete == "" {
			continue
		}
		if set.injections == nil {
			set.injections = make(map[string]map[string]string)
		}
		class := strings.TrimPrefix(b.Concrete, `\`)
		if previous, seen := set.injections[class]; seen && !sameArguments(previous, b.Arguments) {
			set.injections[class] = nil
			continue
		}
		set.injections[class] = b.Arguments
	}
}

func sameArguments(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// setArgument records that the configuration passes service id to the
// constructor parameter key: its position or its $name.
func (d *serviceDefinition) setArgument(key, id string) {
	if key == "" || id == "" {
		return
	}
	if d.args == nil {
		d.args = make(map[string]string)
	}
	d.args[key] = id
}

// phpArguments reads the service arguments a PHP configurator gives the
// services it sets: ->args([service('id'), '$name' => service('id')]) and
// ->arg('$name' or 0, service('id')) (or '@id'), chained on set(). They're keyed by
// where the set() call's method name is.
func (c configCalls) phpArguments() map[uint32]map[string]string {
	var out map[uint32]map[string]string
	record := func(set uint32, key, id string) {
		if key == "" || id == "" {
			return
		}
		if out == nil {
			out = make(map[uint32]map[string]string)
		}
		if out[set] == nil {
			out[set] = make(map[string]string)
		}
		out[set][key] = id
	}
	for _, call := range c.named("args", "arg") {
		set, ok := c.setBelow(call.owner)
		if !ok {
			continue
		}
		if token.EqualFold(call.method, "arg") {
			if len(call.args) == 2 {
				id, _ := c.serviceReference(call.args[1].Value)
				record(set, c.argumentKey(call.args[0].Value, -1), id)
			}
			continue
		}
		list, ok := c.argument(&ast.ArgList{Args: call.args}, "arguments", 0).(*ast.Array)
		if !ok {
			continue
		}
		for i, item := range list.Items {
			if item == nil || item.Unpack {
				continue
			}
			id, _ := c.serviceReference(item.Value)
			record(set, c.argumentKey(item.Key, i), id)
		}
	}
	return out
}

// setBelow finds the set() call a chain of configurator calls starts from.
func (c configCalls) setBelow(e ast.Expr) (uint32, bool) {
	for range 32 {
		call, ok := e.(*ast.MethodCall)
		if !ok {
			return 0, false
		}
		name, ok := call.Name.(*ast.IdentifierExpr)
		if !ok {
			return 0, false
		}
		switch token.FoldName(c.text(name)) {
		case "set":
			return name.Start, true
		case "alias", "load", "defaults", "instanceof":
			return 0, false
		}
		e = call.Object
	}
	return 0, false
}

// argumentKey is the key of a constructor argument: its $name, or its
// position, given when the argument has no key.
func (c configCalls) argumentKey(key ast.Expr, position int) string {
	if key == nil {
		if position < 0 {
			return ""
		}
		return strconv.Itoa(position)
	}
	if s, ok := ast.StringValue(key, c.src); ok && strings.HasPrefix(s, "$") {
		return s
	}
	if n, err := strconv.Atoi(c.text(key)); err == nil && n >= 0 {
		return strconv.Itoa(n)
	}
	return ""
}
