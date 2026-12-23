package checks

import (
	"slices"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// namespaces checks where a file's namespaces are declared. A Blade view
// starts with code of our own, so it isn't checked.
func (c *compileChecker) namespaces(stmts []ast.Stmt) {
	if c.view {
		return
	}
	var first *ast.Namespace
	preceded, mixed := false, false
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.Namespace:
			switch {
			case first == nil && preceded:
				c.report(c.namespaceHead(s), "Namespace declaration statement has to be the very first statement or after any declare call in the script")
			case first != nil && s.Braced != first.Braced && !mixed:
				c.report(c.namespaceHead(s), mixedNamespaces)
				mixed = true
			}
			if first == nil {
				first = s
			}
			c.nestedNamespaces(s)
			continue
		case *ast.Nop, *ast.HaltCompiler:
			continue
		case *ast.Declare:
			if first == nil {
				continue
			}
		case *ast.Use:
			if first == nil && !c.since(token.PHP80) {
				continue
			}
		}
		if first != nil && first.Braced {
			c.report(stmt, "No code may exist outside of namespace {}")
			return
		}
		preceded = true
	}
}

const mixedNamespaces = "Cannot mix bracketed namespace declarations with unbracketed namespace declarations"

func (c *compileChecker) nestedNamespaces(n *ast.Namespace) {
	for _, stmt := range n.Stmts {
		inner, ok := stmt.(*ast.Namespace)
		switch {
		case !ok:
		case inner.Braced:
			c.report(c.namespaceHead(inner), "Namespace declarations cannot be nested")
		default:
			c.report(c.namespaceHead(inner), mixedNamespaces)
		}
	}
}

// namespaceHead is the declaration without the code in its braces.
func (c *compileChecker) namespaceHead(n *ast.Namespace) ast.Span {
	head := keyword(n, "namespace")
	if n.Name != nil {
		head.End = n.Name.End
	}
	return head
}

// jumps checks that no goto enters a loop, a switch or a finally block, or
// leaves a finally block. root is the function or file they are in.
func (c *compileChecker) jumps(root ast.Node, fn *functionScope) {
	if len(fn.gotos) == 0 {
		return
	}
	var loops, finals []ast.Span
	var collect func(ast.Node)
	collect = func(n ast.Node) {
		switch n := n.(type) {
		case *ast.While, *ast.DoWhile, *ast.For, *ast.Foreach, *ast.Switch:
			loops = append(loops, n.Bounds())
		case *ast.Try:
			if n.Finally != nil {
				finals = append(finals, n.Finally.Bounds())
			}
		}
		ast.Children(n, collect)
	}
	ast.Children(root, collect)
	for _, g := range fn.gotos {
		label, ok := fn.labels[c.text(g.Label)]
		if !ok {
			continue
		}
		enters := func(block ast.Span) bool { return startsIn(block, label) && !startsIn(block, g) }
		switch {
		case slices.ContainsFunc(loops, enters):
			c.report(g, "'goto' into loop or switch statement is disallowed")
		case slices.ContainsFunc(finals, enters):
			c.report(g, "jump into a finally block is disallowed")
		case slices.ContainsFunc(finals, func(block ast.Span) bool { return startsIn(block, g) && !startsIn(block, label) }):
			c.report(g, "jump out of a finally block is disallowed")
		}
	}
}

func startsIn(block ast.Span, n ast.Node) bool {
	at := n.Bounds().Start
	return block.Start <= at && at < block.End
}

func (c *compileChecker) traitAdaptation(n *ast.TraitAdaptation) {
	m := n.Modifier
	if m == nil {
		return
	}
	switch m.Kind {
	case token.Static, token.Abstract:
		if c.since(token.PHP83) {
			c.report(m, `Cannot use "`+m.Kind.Text()+`" as method modifier in trait alias`)
			return
		}
	case token.Final, token.Readonly:
		if c.since(token.PHP83) {
			return
		}
	default:
		return
	}
	c.report(m, "Cannot use '"+m.Kind.Text()+"' as method modifier")
}

func (c *compileChecker) constants(n *ast.Const) {
	if len(n.Attrs) > 0 && len(n.Items) > 1 {
		c.report(n.Items[1], "Cannot apply attributes to multiple constants at once")
	}
	for _, item := range n.Items {
		c.constant(item.Value, inValue)
	}
}

func (c *compileChecker) classConstName(name *ast.Identifier) {
	if token.EqualFold(c.text(name), "class") {
		c.report(name, "A class constant must not be called 'class'; it is reserved for class name fetching")
	}
}

// returnedReference checks what a function returning a reference gives back.
func (c *compileChecker) returnedReference(e ast.Expr) {
	if e == nil || !nullsafeChain(e) {
		return
	}
	if _, call := e.(*ast.MethodCall); call && !c.since(token.PHP86) {
		return
	}
	c.report(e, "Cannot take reference of a nullsafe chain")
}

func (c *compileChecker) yielded(value ast.Expr) {
	c.fn.generator = true
	if c.fn.byRef && c.since(token.PHP82) {
		c.returnedReference(value)
	}
}

// partialCall checks a call that makes a closure, such as f(...).
func (c *compileChecker) partialCall(n ast.Node, args *ast.ArgList) {
	if !partial(args) {
		return
	}
	switch n := n.(type) {
	case *ast.New:
		c.report(n, "Cannot create Closure for new expression")
		return
	case *ast.MethodCall:
		if nullsafeChain(n) {
			c.report(n, "Cannot combine nullsafe operator with Closure creation")
			return
		}
	}
	for _, a := range args.Args {
		if a.Unpack {
			c.report(a, "Cannot combine partial application and unpacking")
			return
		}
	}
}
