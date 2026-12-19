package container

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Parameter is a Symfony container parameter a configuration file defines:
// a `parameters:` entry in YAML, or `parameters()->set()` in PHP. Value is
// the value as written when it is a plain scalar, and empty otherwise.
type Parameter struct {
	Name          string
	Value         string
	DefinitionURI string
	Definition    textpos.Range
}

// parameterDefinitions are the parameters one file defines. A later
// definition of a name, such as the app's of a bundle's parameter, replaces
// the earlier one.
type parameterDefinitions []Parameter

func (defs parameterDefinitions) apply(set *bindingSet) {
	for _, p := range defs {
		set.parameters[p.Name] = p
	}
}

// Parameter returns the definition of the container parameter name, or nil.
func (ca *ContainerAnalyzer) Parameter(name string) *Parameter {
	if ca == nil {
		return nil
	}
	p, ok := ca.view.Load().parameters[name]
	if !ok {
		return nil
	}
	return &p
}

// Parameters returns the defined container parameters sorted by name. The
// slice is shared: don't modify it.
func (ca *ContainerAnalyzer) Parameters() []Parameter {
	if ca == nil {
		return nil
	}
	return ca.view.Load().parameterList
}

func (set *bindingSet) sortParameters() {
	set.parameterList = make([]Parameter, 0, len(set.parameters))
	for _, p := range set.parameters {
		set.parameterList = append(set.parameterList, p)
	}
	slices.SortFunc(set.parameterList, func(a, b Parameter) int { return strings.Compare(a.Name, b.Name) })
}

func newParameter(path, name, value string, at textpos.Position, width int) Parameter {
	return Parameter{
		Name:          name,
		Value:         value,
		DefinitionURI: symbols.PathToURI(path),
		Definition:    textpos.Range{Start: at, End: textpos.Position{Line: at.Line, Character: at.Character + width}},
	}
}

// yamlParameterValue is a `parameters:` entry's value worth showing: a plain
// scalar, not the start of a nested list or mapping.
func yamlParameterValue(value string) string {
	if value == "" || value == "|" || value == ">" || strings.HasPrefix(value, "[") || strings.HasPrefix(value, "{") || strings.HasPrefix(value, "&") {
		return ""
	}
	return value
}

// parameterSet reads `$parameters->set('name', value)` on the configurator's
// parameter bag.
func (c configCalls) parameterSet(path string, call configCall, bags map[string]bool) (Parameter, bool) {
	if !token.EqualFold(call.method, "set") || len(call.args) == 0 || !c.isParameterBag(call.owner, bags) {
		return Parameter{}, false
	}
	name, ok := ast.StringValue(call.args[0].Value, c.src)
	if !ok || name == "" {
		return Parameter{}, false
	}
	var value string
	if len(call.args) > 1 {
		value = c.scalarText(call.args[1].Value)
	}
	key := call.args[0].Value.Bounds()
	return newParameter(path, name, value, c.position(call.args[0]), int(key.End-key.Start)), true
}

// arrayParameters reads the parameters key of an array config, written the
// way the parameters key of services.yaml is.
func (c configCalls) arrayParameters(path string, e ast.Expr) parameterDefinitions {
	params, ok := e.(*ast.Array)
	if !ok {
		return nil
	}
	var defs parameterDefinitions
	for _, item := range params.Items {
		name, ok := c.itemKey(item)
		if !ok || name == "" {
			continue
		}
		key := item.Key.Bounds()
		defs = append(defs, newParameter(path, name, c.scalarText(item.Value), c.position(item.Key), int(key.End-key.Start)))
	}
	return defs
}

// scalarText is a literal's value as a parameter's value is shown: strings
// unquoted, numbers and constants as written, anything else empty.
func (c configCalls) scalarText(e ast.Expr) string {
	if value, ok := ast.StringValue(e, c.src); ok {
		return value
	}
	switch e.(type) {
	case *ast.Literal, *ast.ConstFetch:
		return c.text(e)
	}
	return ""
}
