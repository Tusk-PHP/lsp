package checks

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

// hookedProperty is a property with hooks, declared or promoted. Every
// property of an interface is abstract.
type hookedProperty struct {
	v                 *ast.Variable
	typ               ast.Type
	abstract, private bool
}

// emptyHookList reports whether n, a property or promoted parameter, ends in
// braces with no hook in them, which the tree doesn't record.
func (c *compileChecker) emptyHookList(n ast.Node, hooks []*ast.PropertyHook, value ast.Expr) bool {
	return len(hooks) == 0 && strings.HasSuffix(c.text(n), "}") && (value == nil || value.Bounds().End < n.Bounds().End)
}

func (c *compileChecker) hooks(hooks []*ast.PropertyHook, p hookedProperty) {
	if len(hooks) == 0 {
		c.report(p.v, "Property hook list must not be empty")
		return
	}
	if p.abstract && c.class.kind != kindInterface && !slices.ContainsFunc(hooks, func(h *ast.PropertyHook) bool { return h.Body == nil }) {
		c.report(p.v, "Abstract property "+c.propertyDisplay(p.v)+" must specify at least one abstract hook")
		return
	}
	for i, h := range hooks {
		c.params(h.Params)
		c.signatureTypes(h.Params, nil, inClassScope)
		if message := c.hookDecl(h, hooks[:i], p); message != "" {
			c.report(h.Name, message)
		} else {
			c.promotedOutside(h.Params)
		}
	}
}

func (c *compileChecker) propertyDisplay(v *ast.Variable) string {
	return c.class.display() + "::" + c.text(v)
}

// hookDecl returns the first thing PHP refuses in a hook's declaration.
func (c *compileChecker) hookDecl(h *ast.PropertyHook, earlier []*ast.PropertyHook, p hookedProperty) string {
	name := c.text(h.Name)
	inInterface := c.class.kind == kindInterface
	final := hasModifier(h.Modifiers, token.Final)
	switch {
	case final && p.private:
		return "Property hook cannot be both final and private"
	case inInterface && h.Body != nil:
		return "Abstract property hook cannot have body"
	case !p.abstract && h.Body == nil:
		return "Non-abstract property hook must have a body"
	case h.Body == nil && p.private:
		return "Property hook cannot be both abstract and private"
	case h.Body == nil && final:
		return "Property hook cannot be both abstract and final"
	case slices.ContainsFunc(earlier, func(e *ast.PropertyHook) bool { return token.EqualFold(c.text(e.Name), name) }):
		return `Cannot redeclare property hook "` + name + `"`
	case token.EqualFold(name, "get"):
		if c.hasParamList(h) {
			return "get hook of property " + c.propertyDisplay(p.v) + " must not have a parameter list"
		}
		return ""
	case token.EqualFold(name, "set"):
		return c.setHookParam(h, p)
	}
	return `Unknown hook "` + name + `" for property ` + c.propertyDisplay(p.v) + `, expected "get" or "set"`
}

// hasParamList reports whether a hook is written with parentheses, even empty
// ones, which the tree doesn't record: only they can come between its name
// and its body.
func (c *compileChecker) hasParamList(h *ast.PropertyHook) bool {
	if len(h.Params) > 0 {
		return true
	}
	end := h.End
	if h.Body != nil {
		end = h.Body.Bounds().Start
	}
	toks := lexer.Significant(lexer.LexCode(c.text(ast.Span{Start: h.Name.End, End: end}), c.version))
	return len(toks) > 0 && toks[0].Kind == token.LeftParen
}

func (c *compileChecker) setHookParam(h *ast.PropertyHook, p hookedProperty) string {
	if !c.hasParamList(h) {
		return ""
	}
	property := c.propertyDisplay(p.v)
	if len(h.Params) != 1 {
		return c.text(h.Name) + " hook of property " + property + " must accept exactly one parameters"
	}
	param := h.Params[0]
	subject := "Parameter " + c.text(param.Var) + " of set hook " + property
	switch {
	case param.ByRef:
		return subject + " must not be pass-by-reference"
	case param.Variadic:
		return subject + " must not be variadic"
	case param.Default != nil:
		return subject + " must not have a default value"
	case (param.Type == nil) != (p.typ == nil):
		// Whether two written types are compatible takes the classes behind
		// them; with only one written, they never are.
		return "Type of parameter " + c.text(param.Var) + " of hook " + property + "::set must be compatible with property type"
	}
	return ""
}
