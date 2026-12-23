package checks

import (
	"strings"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

func isRelativeClass(name string) bool {
	return token.EqualFold(name, "self") || token.EqualFold(name, "parent") || token.EqualFold(name, "static")
}

// builtinTypeName returns name in lower case when it is a type of PHP's own,
// which no class can be called, or "".
func (c *compileChecker) builtinTypeName(name string) string {
	if len(name) > len("iterable") {
		return ""
	}
	switch lower := token.FoldName(name); lower {
	case "int", "float", "bool", "string", "true", "false", "null", "void", "iterable", "object":
		return lower
	case "mixed":
		if c.since(token.PHP80) {
			return lower
		}
	case "never":
		if c.since(token.PHP81) {
			return lower
		}
	}
	return ""
}

func (c *compileChecker) reservedClassName(name string) bool {
	return isRelativeClass(name) || c.builtinTypeName(name) != ""
}

// reservedAs words PHP's message for a reserved name used as kind, which
// changed twice.
func (c *compileChecker) reservedAs(name, kind string) string {
	if c.since(token.PHP84) {
		article := "a "
		if kind == "interface" || kind == "enum" {
			article = "an "
		}
		return `Cannot use "` + name + `" as ` + article + kind + " name as it is reserved"
	}
	return "Cannot use '" + name + "' as class name as it is reserved"
}

func (c *compileChecker) declaredName(name *ast.Identifier, kind string) {
	if name != nil && c.reservedClassName(c.text(name)) {
		c.report(name, c.reservedAs(c.text(name), kind))
	}
}

// rootedRelativeClass reports whether a class is written \self, \parent or
// \static, which mean nothing from the root namespace.
func rootedRelativeClass(name string) bool {
	return strings.HasPrefix(name, `\`) && isRelativeClass(name[1:])
}

func invalidClassName(name string) string {
	return "'" + name + "' is an invalid class name"
}

// inherited checks the names after extends, implements and use.
func (c *compileChecker) inherited(kind string, names ...*ast.Name) {
	for _, n := range names {
		if n == nil {
			continue
		}
		switch name := c.text(n); {
		case rootedRelativeClass(name):
			c.report(n, invalidClassName(name))
		case !isRelativeClass(name):
		case c.since(token.PHP84):
			c.report(n, `Cannot use "`+name+`" as `+kind+" name, as it is reserved")
		case c.since(token.PHP80):
			c.report(n, "Cannot use '"+name+"' as "+kind+" name, as it is reserved")
		default:
			c.report(n, "Cannot use '"+name+"' as "+kind+" name as it is reserved")
		}
	}
}

func (c *compileChecker) catchTypes(n *ast.Catch) {
	for _, t := range n.Types {
		switch name := c.text(t); {
		case rootedRelativeClass(name):
			c.report(t, invalidClassName(name))
		case isRelativeClass(name):
			c.report(t, "Bad class name in the catch statement")
		}
	}
}

// classReference checks a class used in an expression, such as \self in
// new \self.
func (c *compileChecker) classReference(e ast.Expr) {
	if n, ok := e.(*ast.ConstFetch); ok {
		if name := c.text(n); rootedRelativeClass(name) {
			c.report(n, invalidClassName(name))
		}
	}
}

func (c *compileChecker) classConstReference(n *ast.ClassConstFetch) {
	if _, named := n.Name.(*ast.IdentifierExpr); named && token.EqualFold(c.text(n.Name), "class") {
		return
	}
	c.classReference(n.Class)
}

func (c *compileChecker) imports(n *ast.Use) {
	for _, item := range n.Items {
		if item.Kind != token.Use {
			continue
		}
		name := strings.TrimPrefix(c.text(item.Name), `\`)
		if n.Prefix != nil {
			name = strings.TrimPrefix(c.text(n.Prefix), `\`) + `\` + name
		}
		as := lexer.LastSegment(name)
		if item.Alias != nil {
			as = c.text(item.Alias)
		}
		if c.reservedClassName(as) {
			c.report(item, "Cannot use "+name+" as "+as+" because '"+as+"' is a special class name")
		}
	}
}

// namedTypeError returns PHP's message for a type's name: a qualified name
// can't end in one of PHP's own types, and older versions reserve names
// before they give them a meaning.
func (c *compileChecker) namedTypeError(n *ast.NamedType) string {
	written := c.text(n.Name)
	if strings.IndexByte(written, '\\') < 0 {
		return c.unknownLiteralType(written)
	}
	last := lexer.LastSegment(written)
	builtin := c.builtinTypeName(last)
	laterType := c.since(token.PHP85) && (token.EqualFold(last, "array") || token.EqualFold(last, "callable"))
	if builtin == "" && !isRelativeClass(last) && !laterType {
		return ""
	}
	qualifier := written[:len(written)-len(last)]
	if qualifier != `\` && !token.EqualFold(qualifier, `namespace\`) {
		name := strings.TrimPrefix(written, `\`)
		switch {
		case token.EqualFold(qualifier[:strings.IndexByte(qualifier[1:], '\\')+2], `namespace\`):
			// What it names takes the namespace around it.
			return ""
		case c.since(token.PHP84):
			return `Cannot use "` + name + `" as a type name as it is reserved`
		}
		return "Cannot use '" + name + "' as class name as it is reserved"
	}
	switch {
	case laterType && qualifier == `\`:
		return `Cannot use "` + last + `" as a type name as it is reserved`
	case builtin != "":
		if message := c.unknownLiteralType(last); message != "" {
			return message
		}
		return "Type declaration '" + builtin + "' must be unqualified"
	case qualifier != `\`:
		return ""
	case token.EqualFold(last, "static") && c.since(token.PHP85):
		return "Type declaration 'static' must be unqualified"
	}
	return invalidClassName(written)
}

// unknownLiteralType returns PHP's message for null, false or true as a type
// in a version that reserves the name without knowing the type.
func (c *compileChecker) unknownLiteralType(name string) string {
	isTrue := token.EqualFold(name, "true") && !c.since(token.PHP82)
	if isTrue || !c.since(token.PHP80) && (token.EqualFold(name, "null") || token.EqualFold(name, "false")) {
		return "Cannot use '" + name + "' as class name as it is reserved"
	}
	return ""
}

// standalone returns PHP's message for a type made only of null and false,
// which it accepts from 8.2.
func (c *compileChecker) standalone(t ast.Type) string {
	if !c.since(token.PHP80) || c.since(token.PHP82) {
		return ""
	}
	if n, ok := t.(*ast.NullableType); ok {
		t = n.Inner
	}
	members := []ast.Type{t}
	if u, ok := t.(*ast.UnionType); ok {
		if c.redundantMember(u) != "" {
			return ""
		}
		members = u.Types
	}
	message := ""
	for _, m := range members {
		switch {
		case c.isNamed(m, "false"):
			message = "False can not be used as a standalone type"
		case !c.isNamed(m, "null"):
			return ""
		case message == "":
			message = "Null can not be used as a standalone type"
		}
	}
	return message
}
