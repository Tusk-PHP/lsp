package checks

import (
	"slices"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// keyword is the span of the keyword n starts with, for an error about a
// whole block.
func keyword(n ast.Node, word string) ast.Span {
	start := n.Bounds().Start
	return ast.Span{Start: start, End: start + uint32(len(word))}
}

func (c *compileChecker) try(n *ast.Try) {
	if len(n.Catches) == 0 && n.Finally == nil {
		c.report(keyword(n, "try"), "Cannot use try without catch or finally")
	}
}

func (c *compileChecker) switchDefaults(n *ast.Switch) {
	seen := false
	for _, branch := range n.Cases {
		if branch.Cond != nil {
			continue
		}
		if seen {
			c.report(keyword(branch, "default"), "Switch statements may only contain one default clause")
		}
		seen = true
	}
}

func (c *compileChecker) matchDefaults(n *ast.Match) {
	seen := false
	for _, arm := range n.Arms {
		if len(arm.Conds) > 0 {
			continue
		}
		if seen {
			c.report(keyword(arm, "default"), "Match expressions may only contain one default arm")
		}
		seen = true
	}
}

func (c *compileChecker) statics(n *ast.Static) {
	for _, v := range n.Vars {
		if !c.since(token.PHP83) {
			c.constant(v.Default, inValue)
		}
		name := c.text(v.Var)
		switch {
		case name == "$this":
			c.report(v.Var, "Cannot use $this as static variable")
		case !c.since(token.PHP83):
		case c.fn.statics[name], c.fn.closure != nil && c.usesVariable(c.fn.closure, name):
			c.report(v.Var, "Duplicate declaration of static variable "+name)
		default:
			if c.fn.statics == nil {
				c.fn.statics = map[string]bool{}
			}
			c.fn.statics[name] = true
		}
	}
}

func (c *compileChecker) usesVariable(closure *ast.Closure, name string) bool {
	return slices.ContainsFunc(closure.Uses, func(u *ast.ClosureUse) bool { return c.text(u.Var) == name })
}

func (c *compileChecker) pipe(n *ast.Binary) {
	if arrow, ok := n.Right.(*ast.ArrowFunction); ok && !arrow.Parenthesized() {
		c.report(arrow, "Arrow functions on the right hand side of |> must be parenthesized")
	}
}
