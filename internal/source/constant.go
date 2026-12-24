package sourcectx

import (
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

// Constant is the constant the name at the cursor stands for, in a use, a
// `use const` or a `const` outside a class. ok is false when the cursor isn't
// on such a name, and the constant nil when PHP wouldn't find one.
func (c *NameContext) Constant(r *resolve.Resolver) (constant *symbols.Symbol, ok bool) {
	if c.constant == "" {
		return nil, false
	}
	return c.constantNamed(r, c.constant), true
}

func (c *NameContext) constantNamed(r *resolve.Resolver, name string) *symbols.Symbol {
	return r.Constant(name, c.File.NamespaceAt(c.Position.Line, c.Position.Character))
}

// readConstant notes that the name at the cursor is a constant's when n, which
// the cursor is in, holds it.
func (at *cursorDeclarations) readConstant(n ast.Node) {
	switch n := n.(type) {
	case *ast.Call:
		at.notConstant = n.Callee
	case *ast.New:
		at.notConstant = n.Class
	case *ast.StaticCall:
		at.notConstant = n.Class
	case *ast.StaticPropertyFetch:
		at.notConstant = n.Class
	case *ast.ClassConstFetch:
		at.notConstant = n.Class
	case *ast.InstanceOf:
		at.notConstant = n.Class
	case *ast.ConstFetch:
		if n.Name != nil && at.notConstant != ast.Expr(n) {
			at.constant = n.Name.Text(at.doc.source)
		}
	case *ast.Const:
		for _, item := range n.Items {
			if item.Name != nil && at.in(item.Name.Span) {
				at.constant = `\` + at.doc.classFQN(at.ns, item.Name)
			}
		}
	}
}

func (at *cursorDeclarations) in(span ast.Span) bool {
	return span.Start <= at.offset && at.offset <= span.End
}
