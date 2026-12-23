package checks

import (
	"slices"
	"strconv"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// magicMethod is the signature PHP expects of a magic method.
type magicMethod struct {
	params  []string // the type each parameter must accept
	any     bool     // any parameters are fine
	static  bool
	returns string
	// before80 is set for the methods whose parameters PHP 7.4 checks.
	before80 bool
}

var magicSignatures = map[string]magicMethod{
	"__get":         {params: []string{"string"}, before80: true},
	"__set":         {params: []string{"string", ""}, returns: "void", before80: true},
	"__isset":       {params: []string{"string"}, returns: "bool", before80: true},
	"__unset":       {params: []string{"string"}, returns: "void", before80: true},
	"__call":        {params: []string{"string", "array"}, before80: true},
	"__callstatic":  {params: []string{"string", "array"}, static: true, before80: true},
	"__tostring":    {returns: "string", before80: true},
	"__debuginfo":   {returns: "?array", before80: true},
	"__invoke":      {any: true},
	"__serialize":   {returns: "array"},
	"__unserialize": {params: []string{"array"}, returns: "void"},
	"__set_state":   {params: []string{"array"}, static: true, returns: "object"},
	"__sleep":       {returns: "array"},
	"__wakeup":      {returns: "void"},
	"__destruct":    {before80: true},
	"__clone":       {returns: "void", before80: true},
}

// magicSignature reports the first thing PHP refuses in a magic method's
// signature, in the order it looks. That a constructor, a destructor or
// __clone can't be static, or have a return type, is checked in methodDecl.
func (c *compileChecker) magicSignature(n *ast.Method, lower string) {
	want, ok := magicSignatures[lower]
	if !ok || !want.before80 && !c.since(token.PHP80) {
		return
	}
	if message := c.magicParams(n, lower, want); message != "" {
		c.report(n.Name, message)
		return
	}
	if !c.since(token.PHP80) {
		return
	}
	static := hasModifier(n.Modifiers, token.Static)
	_, checkedElsewhere := magicMethodRoles[lower]
	switch {
	case checkedElsewhere:
	case want.static && !static:
		c.report(n.Name, "Method "+c.methodDisplay(n)+" must be static")
		return
	case !want.static && static:
		c.report(n.Name, "Method "+c.methodDisplay(n)+" cannot be static")
		return
	}
	for i, typ := range want.params {
		if p := n.Params[i]; typ != "" && !c.accepts(p.Type, typ) {
			c.report(p.Type, c.methodDisplay(n)+": Parameter #"+strconv.Itoa(i+1)+" ("+c.text(p.Var)+") must be of type "+typ+" when declared")
			return
		}
	}
	if n.ReturnType != nil && want.returns != "" && c.standalone(n.ReturnType) == "" && !c.returnsOnly(n.ReturnType, want.returns) {
		c.report(n.ReturnType, c.methodDisplay(n)+": Return type must be "+want.returns+" when declared")
	}
}

func (c *compileChecker) magicParams(n *ast.Method, lower string, want magicMethod) string {
	if want.any {
		return ""
	}
	count := len(n.Params)
	if count > 0 && n.Params[count-1].Variadic {
		count--
	}
	subject := "Method " + c.methodDisplay(n)
	switch {
	case len(want.params) == 0 && len(n.Params) > 0:
		switch {
		case c.since(token.PHP80):
		case lower == "__destruct":
			subject = "Destructor " + c.methodDisplay(n)
		case lower == "__clone":
			return subject + " cannot accept any arguments"
		}
		return subject + " cannot take arguments"
	case count != len(want.params) || count != len(n.Params):
		noun := " arguments"
		if len(want.params) == 1 {
			noun = " argument"
		}
		return subject + " must take exactly " + strconv.Itoa(len(want.params)) + noun
	case slices.ContainsFunc(n.Params, func(p *ast.Param) bool { return p.ByRef }):
		return subject + " cannot take arguments by reference"
	}
	return ""
}

// accepts reports whether a parameter's type takes values of typ.
func (c *compileChecker) accepts(t ast.Type, typ string) bool {
	switch t := t.(type) {
	case nil:
		return true
	case *ast.NullableType:
		return c.accepts(t.Inner, typ)
	case *ast.UnionType:
		return slices.ContainsFunc(t.Types, func(m ast.Type) bool { return c.accepts(m, typ) })
	}
	return c.isNamed(t, typ) || c.isNamed(t, "mixed") || typ == "array" && c.isNamed(t, "iterable") && c.since(token.PHP82)
}

// returnsOnly reports whether everything a return type allows is a typ.
func (c *compileChecker) returnsOnly(t ast.Type, typ string) bool {
	switch t := t.(type) {
	case *ast.NullableType:
		return typ == "?array" && c.returnsOnly(t.Inner, typ)
	case *ast.UnionType:
		return !slices.ContainsFunc(t.Types, func(m ast.Type) bool { return !c.returnsOnly(m, typ) })
	case *ast.IntersectionType:
		return typ == "object"
	}
	name := c.builtinType(t)
	switch {
	case name == "never":
		return true
	case name == "" || name == "static":
		return typ == "object"
	case typ == "bool":
		return name == "bool" || name == "false" || name == "true"
	case typ == "?array":
		return name == "array" || name == "null"
	}
	return name == typ
}
