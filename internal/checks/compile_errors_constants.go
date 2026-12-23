package checks

import (
	"slices"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// constantPlace is where a constant expression is written.
type constantPlace uint8

const (
	// inValue is a constant, a parameter's default, a static variable or an
	// attribute's argument: PHP can wait to create an object there.
	inValue constantPlace = iota
	// inMember is a class constant, a property's default or an enum case.
	inMember
)

const invalidConstant = "Constant expression contains invalid operations"

// constant reports the first thing PHP refuses in a constant expression.
func (c *compileChecker) constant(e ast.Expr, place constantPlace) {
	if at, message := c.constantError(e, place); message != "" {
		c.report(at, message)
	}
}

// constantError returns the first part of e that PHP refuses in a constant
// expression, and its message.
func (c *compileChecker) constantError(e ast.Expr, place constantPlace) (ast.Node, string) {
	switch n := e.(type) {
	case nil, *ast.Literal, *ast.MagicConst, *ast.ConstFetch, *ast.StringPart, *ast.IdentifierExpr:
		return nil, ""
	case *ast.InterpolatedString:
		if n.Kind == token.Backtick {
			break
		}
		return c.firstConstantError(place, n.Parts...)
	case *ast.Array:
		return c.constantArray(n, place)
	case *ast.Binary:
		switch n.Op {
		case token.BooleanAnd, token.BooleanOr, token.And, token.Or, token.Coalesce:
			// PHP drops the right side when the left one settles it.
			return c.constantError(n.Left, place)
		case token.Pipe:
			return n, invalidConstant
		}
		return c.firstConstantError(place, n.Left, n.Right)
	case *ast.Ternary:
		// PHP drops the branch it doesn't take when it knows which one.
		return c.constantError(n.Cond, place)
	case *ast.Unary:
		switch n.Op {
		case token.Plus, token.Minus, token.Bang, token.Tilde:
			return c.constantError(n.Operand, place)
		}
	case *ast.ArrayDimFetch:
		return c.firstConstantError(place, n.Array, n.Dim)
	case *ast.PropertyFetch:
		if c.since(token.PHP82) {
			return c.firstConstantError(place, n.Object, n.Name)
		}
	case *ast.ClassConstFetch:
		return c.constantOfClass(n, place)
	case *ast.Cast:
		switch {
		case !c.since(token.PHP85):
		case n.Kind == token.ObjectCast && place == inMember:
			return n, "Object casts are not supported in this context"
		default:
			return c.constantError(n.Operand, place)
		}
	case *ast.New:
		if c.since(token.PHP81) {
			return c.constantNew(n, place)
		}
	case *ast.Closure:
		switch {
		case !c.since(token.PHP85):
		case !n.Static:
			return n, "Closures in constant expressions must be static"
		case len(n.Uses) > 0:
			return n.Uses[0], "Cannot use(...) variables in constant expression"
		default:
			return nil, ""
		}
	case *ast.Call:
		if c.since(token.PHP85) && partial(n.Args) {
			return c.constantCallable(n)
		}
	case *ast.StaticCall:
		if c.since(token.PHP85) && partial(n.Args) {
			return c.constantStaticCallable(n)
		}
	}
	return e, invalidConstant
}

func (c *compileChecker) firstConstantError(place constantPlace, exprs ...ast.Expr) (ast.Node, string) {
	for _, e := range exprs {
		if at, message := c.constantError(e, place); message != "" {
			return at, message
		}
	}
	return nil, ""
}

func (c *compileChecker) constantArray(n *ast.Array, place constantPlace) (ast.Node, string) {
	for _, item := range n.Items {
		switch {
		case item == nil:
			continue
		case item.ByRef:
			return item, invalidConstant
		}
		if at, message := c.firstConstantError(place, item.Key, item.Value); message != "" {
			return at, message
		}
	}
	return nil, ""
}

func (c *compileChecker) constantOfClass(n *ast.ClassConstFetch, place constantPlace) (ast.Node, string) {
	name, isIdentifier := n.Name.(*ast.IdentifierExpr)
	ofClass := isIdentifier && token.EqualFold(c.text(name), "class")
	switch {
	case c.isStatic(n.Class) && ofClass:
		return n, "static::class cannot be used for compile-time class name resolution"
	case c.isStatic(n.Class):
		return n.Class, `"static::" is not allowed in compile-time constants`
	case namedDirectly(n.Class):
		return c.constantError(n.Name, place)
	case ofClass && c.since(token.PHP80):
		return n, "(expression)::class cannot be used in constant expressions"
	case ofClass:
		return n, "Cannot use ::class with dynamic class name"
	}
	if _, isString := n.Class.(*ast.Literal); isString {
		return c.constantError(n.Name, place)
	}
	return n.Class, "Dynamic class names are not allowed in compile-time class constant references"
}

func (c *compileChecker) constantNew(n *ast.New, place constantPlace) (ast.Node, string) {
	switch {
	case place == inMember:
		return n, "New expressions are not supported in this context"
	case n.Anonymous != nil:
		return n, "Cannot use anonymous class in constant expression"
	case c.isStatic(n.Class):
		return n.Class, `"static" is not allowed in compile-time constants`
	case !namedDirectly(n.Class):
		return n.Class, "Cannot use dynamic class name in constant expression"
	case n.Args == nil:
		return nil, ""
	case partial(n.Args) && c.since(token.PHP85):
		return n, "Cannot create Closure for new expression"
	case partial(n.Args):
		return n, invalidConstant
	}
	for _, a := range n.Args.Args {
		if a.Unpack {
			return a, "Argument unpacking in constant expressions is not supported"
		}
		if at, message := c.constantError(a.Value, place); message != "" {
			return at, message
		}
	}
	return nil, ""
}

func (c *compileChecker) constantCallable(n *ast.Call) (ast.Node, string) {
	if _, isString := n.Callee.(*ast.Literal); isString || namedDirectly(n.Callee) {
		return nil, ""
	}
	return n.Callee, "Cannot use dynamic function name in constant expression"
}

func (c *compileChecker) constantStaticCallable(n *ast.StaticCall) (ast.Node, string) {
	switch {
	case c.isStatic(n.Class):
		return n.Class, `"static" is not allowed in compile-time constants`
	case !namedDirectly(n.Class):
		return n.Class, "Cannot use dynamic class name in constant expression"
	}
	switch n.Name.(type) {
	case *ast.IdentifierExpr, *ast.Literal:
		return nil, ""
	}
	return n.Name, "Cannot use dynamic method name in constant expression"
}

// namedDirectly reports whether a class or function is written as a name, not
// as an expression that gives one: (A) reads the constant A.
func namedDirectly(e ast.Expr) bool {
	name, ok := e.(*ast.ConstFetch)
	return ok && !name.Parenthesized()
}

func (c *compileChecker) isStatic(class ast.Expr) bool {
	return namedDirectly(class) && token.EqualFold(c.text(class), "static")
}

// partial reports whether a call only makes a closure: f(...) or f(?).
func partial(args *ast.ArgList) bool {
	return args != nil && (args.RestPlaceholder || slices.ContainsFunc(args.Args, func(a *ast.Arg) bool { return a.Placeholder }))
}

// attributeArgs checks an attribute's arguments, which are constant
// expressions.
func (c *compileChecker) attributeArgs(n *ast.Attribute) {
	if n.Args == nil {
		return
	}
	if partial(n.Args) {
		c.report(n, "Cannot create Closure as attribute argument")
		return
	}
	for _, a := range n.Args.Args {
		if a.Unpack {
			c.report(a, "Cannot use unpacking in attribute argument list")
			return
		}
		c.constant(a.Value, inValue)
	}
}
