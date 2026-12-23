package checks

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/lexer"
)

// nullsafeChain reports whether reaching e goes through ?->, which leaves
// nothing to write to when it stops early. A ?-> inside an index, a dynamic
// name or an argument is a read of its own.
func nullsafeChain(e ast.Expr) bool {
	for {
		switch n := e.(type) {
		case *ast.PropertyFetch:
			if n.Nullsafe {
				return true
			}
			e = n.Object
		case *ast.MethodCall:
			if n.Nullsafe {
				return true
			}
			e = n.Object
		case *ast.ArrayDimFetch:
			e = n.Array
		case *ast.StaticPropertyFetch:
			e = n.Class
		default:
			return false
		}
	}
}

// writeError returns PHP's message for writing to e, or "" when it can be
// written to or something else reports it.
func writeError(e ast.Expr) string {
	switch e.(type) {
	case *ast.Call:
		return "Can't use function return value in write context"
	case *ast.MethodCall, *ast.StaticCall:
		return "Can't use method return value in write context"
	}
	if nullsafeChain(e) {
		return "Can't use nullsafe operator in write context"
	}
	return ""
}

func (c *compileChecker) written(e ast.Expr) {
	if list, ok := e.(*ast.List); ok {
		c.destructured(list)
	} else if message := writeError(e); message != "" {
		c.report(e, message)
	}
}

func (c *compileChecker) destructured(list *ast.List) {
	first := slices.IndexFunc(list.Items, func(i *ast.ArrayItem) bool { return i != nil })
	if first < 0 {
		c.report(list, "Cannot use empty list")
		return
	}
	// Keys are reported once: the first odd entry is the one to look at.
	keyed, reported := list.Items[first].Key != nil, false
	for _, item := range list.Items {
		switch {
		case item == nil:
			if keyed && !reported {
				c.report(list, "Cannot use empty array entries in keyed array assignment")
				reported = true
			}
			continue
		case item.Unpack:
			c.report(item, "Spread operator is not supported in assignments")
			reported = true
			continue
		case !reported && (item.Key != nil) != keyed:
			c.report(item, "Cannot mix keyed and unkeyed array entries in assignments")
			reported = true
		}
		c.destructuredInto(list, item.Value)
	}
}

func (c *compileChecker) destructuredInto(list *ast.List, e ast.Expr) {
	switch e := e.(type) {
	case *ast.List:
		if e.Short != list.Short {
			c.report(e, "Cannot mix [] and list()")
		}
		c.destructured(e)
		return
	case *ast.Array:
		c.report(e, "Cannot assign to array(), use [] instead")
		return
	}
	switch message := writeError(e); {
	case nullsafeChain(e) || message == "" && !isVariable(e):
		c.report(e, "Assignments can only happen to writable values")
	case message != "":
		c.report(e, message)
	}
}

// isVariable reports whether e is what PHP's grammar calls a variable, calls
// aside: something that names a place a value is kept.
func isVariable(e ast.Expr) bool {
	switch e.(type) {
	case *ast.Variable, *ast.VariableVariable, *ast.PropertyFetch, *ast.StaticPropertyFetch, *ast.ArrayDimFetch:
		return true
	}
	return false
}

func (c *compileChecker) foreachTargets(n *ast.Foreach) {
	switch n.Key.(type) {
	case nil:
	case *ast.List, *ast.Array:
		c.report(n.Key, "Cannot use list as key element")
	default:
		if c.keyByReference(n) {
			c.report(n.Key, "Key element cannot be a reference")
		}
		c.written(n.Key)
	}
	c.written(n.Value)
}

// keyByReference reports whether a foreach key has an &, which the tree
// doesn't record.
func (c *compileChecker) keyByReference(n *ast.Foreach) bool {
	between := c.text(ast.Span{Start: n.Subject.Bounds().End, End: n.Key.Bounds().Start})
	if !strings.Contains(between, "&") {
		return false
	}
	before := lexer.Significant(lexer.LexCode(between, c.version))
	return len(before) > 0 && lexer.IsAmpersand(before[len(before)-1].Kind)
}

func (c *compileChecker) isset(n *ast.Isset) {
	for _, v := range n.Vars {
		if !isVariable(v) {
			c.report(v, `Cannot use isset() on the result of an expression (you can use "null !== expression" instead)`)
		}
	}
}

// array checks an array that is read: one that is destructured into is an
// ast.List.
func (c *compileChecker) array(n *ast.Array) {
	if slices.Contains(n.Items, nil) {
		c.report(n, "Cannot use empty array elements in arrays")
	}
	for _, item := range n.Items {
		if item != nil && item.ByRef {
			c.written(item.Value)
		}
	}
}
