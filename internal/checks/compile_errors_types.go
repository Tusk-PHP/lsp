package checks

import (
	"slices"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// refusedType returns PHP's message for a type it refuses wherever it is
// written, or "" when the type is fine or a finding elsewhere covers it.
// Before PHP 8.0 there are no unions, mixed and never are class names, and
// what PHP says about ?void depends on where it is.
func (c *compileChecker) refusedType(t ast.Type) string {
	if !c.since(token.PHP80) {
		return ""
	}
	var has func(name string) bool
	switch t := t.(type) {
	case *ast.NullableType:
		if c.isNamed(t.Inner, "mixed") {
			return "Type mixed cannot be marked as nullable since mixed already includes null"
		}
		has = func(name string) bool { return c.isNamed(t.Inner, name) }
	case *ast.UnionType:
		has = func(name string) bool {
			return slices.ContainsFunc(t.Types, func(m ast.Type) bool { return c.isNamed(m, name) })
		}
		if has("mixed") {
			return "Type mixed can only be used as a standalone type"
		}
	default:
		return ""
	}
	switch {
	case has("void"):
		return "Void can only be used as a standalone type"
	case has("never") && c.since(token.PHP81):
		return "never can only be used as a standalone type"
	}
	return ""
}

// isNamed reports whether t is the type of that lower-case name. Most types
// differ in length, so it is cheaper than folding the name.
func (c *compileChecker) isNamed(t ast.Type, name string) bool {
	named, ok := t.(*ast.NamedType)
	return ok && int(named.End-named.Start) == len(name) && token.EqualFold(c.text(named.Name), name)
}

func (c *compileChecker) typeAnywhere(t ast.Type) {
	if message := c.refusedType(t); message != "" {
		c.report(t, message)
	}
}

// valueless returns "void" or "never" when t is that type, which nothing but
// a return can have.
func (c *compileChecker) valueless(t ast.Type) string {
	if nullable, ok := t.(*ast.NullableType); ok && !c.since(token.PHP80) {
		t = nullable.Inner
	}
	switch {
	case c.isNamed(t, "void"):
		return "void"
	case c.isNamed(t, "never") && c.since(token.PHP81):
		return "never"
	}
	return ""
}

// notForMembers returns how to show a type a property or class constant can't
// have, or "" when it can have it.
func (c *compileChecker) notForMembers(t ast.Type) string {
	if name := c.valueless(t); name != "" {
		return name
	}
	isCallable := func(t ast.Type) bool { return c.isNamed(t, "callable") }
	switch t := t.(type) {
	case *ast.NamedType:
		if isCallable(t) {
			return "callable"
		}
	case *ast.NullableType:
		switch {
		case !isCallable(t.Inner):
		case c.since(token.PHP80):
			return "?callable"
		default:
			return "callable"
		}
	case *ast.UnionType:
		if slices.ContainsFunc(t.Types, isCallable) && c.refusedType(t) == "" {
			return c.text(t)
		}
	}
	return ""
}

// classScope is what self, parent and static mean where a type is written.
type classScope uint8

const (
	noClassScope classScope = iota
	inClassScope
)

func (c *compileChecker) relativeTypes(t ast.Type, scope classScope) {
	switch t := t.(type) {
	case *ast.NullableType:
		c.relativeTypes(t.Inner, scope)
	case *ast.UnionType:
		for _, m := range t.Types {
			c.relativeTypes(m, scope)
		}
	case *ast.IntersectionType:
		for _, m := range t.Types {
			c.relativeTypes(m, scope)
		}
	case *ast.NamedType:
		name := ""
		for _, relative := range [...]string{"self", "parent", "static"} {
			if c.isNamed(t, relative) {
				name = relative
			}
		}
		switch {
		case name == "":
		case scope == noClassScope:
			c.report(t, `Cannot use "`+name+`" when no class scope is active`)
		case name == "parent" && c.class.parentless && c.since(token.PHP80):
			c.report(t, `Cannot use "parent" when current class scope has no parent`)
		}
	}
}

func (c *compileChecker) signatureTypes(params []*ast.Param, returnType ast.Type, scope classScope) {
	for _, p := range params {
		c.relativeTypes(p.Type, scope)
	}
	c.relativeTypes(returnType, scope)
}

func (c *compileChecker) classConst(n *ast.ClassConst) {
	c.relativeTypes(n.Type, inClassScope)
	if typ := c.notForMembers(n.Type); typ != "" && len(n.Items) > 0 {
		c.report(n.Type, "Class constant "+c.class.display()+"::"+c.text(n.Items[0].Name)+" cannot have type "+typ)
	}
}

func setVisibility(mods []*ast.Modifier) (token.Kind, bool) {
	for _, m := range mods {
		switch m.Kind {
		case token.PublicSet:
			return token.Public, true
		case token.ProtectedSet:
			return token.Protected, true
		case token.PrivateSet:
			return token.Private, true
		}
	}
	return 0, false
}

// weakerThan reports whether a property with these modifiers can be written
// from more places than it can be read.
func weakerThan(mods []*ast.Modifier, set token.Kind) bool {
	switch {
	case hasModifier(mods, token.Private):
		return set != token.Private
	case hasModifier(mods, token.Protected):
		return set == token.Public
	}
	return false
}

// propertyDecl reports the first thing PHP refuses in a property's type and
// modifiers, declared or promoted, and whether there was one.
func (c *compileChecker) propertyDecl(mods []*ast.Modifier, typ ast.Type, v *ast.Variable, hooked bool) bool {
	name := func() string { return c.class.display() + "::" + c.text(v) }
	static, readonly := hasModifier(mods, token.Static), c.readonly(mods)
	set, asymmetric := setVisibility(mods)
	refused := c.notForMembers(typ)
	switch {
	case static && asymmetric && !c.since(token.PHP85):
		c.report(v, "Static property may not have asymmetric visibility")
	case refused != "":
		c.report(typ, "Property "+name()+" cannot have type "+refused)
	case readonly && typ == nil:
		c.report(v, "Readonly property "+name()+" must have type")
	case readonly && static:
		c.report(v, "Static property "+name()+" cannot be readonly")
	case readonly && hooked:
		c.report(v, "Hooked properties cannot be readonly")
	case asymmetric && typ == nil:
		c.report(v, "Property with asymmetric visibility "+name()+" must have type")
	case asymmetric && weakerThan(mods, set):
		c.report(v, "Visibility of property "+name()+" must not be weaker than set visibility")
	default:
		return false
	}
	return true
}

func (c *compileChecker) readonly(mods []*ast.Modifier) bool {
	return c.class.readonly || hasModifier(mods, token.Readonly)
}

// promotedProperties checks the properties a constructor declares. PHP
// refuses promotion anywhere else, whatever the property is.
func (c *compileChecker) promotedProperties(n *ast.Method) {
	if n.Body == nil || !token.EqualFold(c.text(n.Name), "__construct") {
		return
	}
	for _, p := range n.Params {
		if promoted(p) && c.valueless(p.Type) == "" {
			c.propertyDecl(p.Modifiers, p.Type, p.Var, len(p.Hooks) > 0)
		}
	}
}
