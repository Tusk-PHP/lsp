package sourcectx

import (
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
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

// StandaloneSymbol is what the word at the cursor names when it is neither a
// constant (see Constant), a called function nor a member access: a class, a
// function an import names, or, in a comment or a string, anything.
func (c *NameContext) StandaloneSymbol(r *resolve.Resolver) *symbols.Symbol {
	if sym := r.Index.LookupNonConstant(r.ResolveClassName(c.SymbolText, c.File)); sym != nil {
		return sym
	}
	if sym := r.Index.LookupNonConstant(c.SymbolText); sym != nil {
		return sym
	}
	if !c.inCode {
		name := c.SymbolText
		if c.InString {
			name = `\` + name // a string names a constant in full
		}
		if sym := c.constantNamed(r, name); sym != nil {
			return sym
		}
	}
	return r.Index.LookupStandalone(c.SymbolText, c.EnclosingFQN)
}

func (c *NameContext) constantNamed(r *resolve.Resolver, name string) *symbols.Symbol {
	return r.Constant(name, c.File.NamespaceAt(c.Position.Line, c.Position.Character))
}

// readName notes what the name at the cursor is when n, which the cursor is
// in, holds it.
func (at *cursorDeclarations) readName(n ast.Node) {
	switch n := n.(type) {
	case *ast.Name, *ast.Identifier:
		at.inCode = true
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
	case *ast.Use:
		for _, item := range n.Items {
			if item.Kind == token.Const && item.Name != nil && at.in(item.Span) {
				at.readImport(item)
			}
		}
	}
}

// readImport notes that the cursor is on the constant item imports, by its
// full name: the group's prefix included.
func (at *cursorDeclarations) readImport(item *ast.UseItem) {
	line, col := at.doc.offsets.Position(item.Name.Start)
	for _, u := range at.ns.Uses {
		if u.StartLine == line && u.StartCol == col {
			at.constant = `\` + u.FullName
		}
	}
}

// encloseNames notes that the cursor is on a class's own name or on one it
// extends or implements.
func (at *cursorDeclarations) encloseNames(name *ast.Identifier, supertypes ...*ast.Name) {
	at.inCode = at.inCode || name != nil && at.in(name.Span)
	for _, supertype := range supertypes {
		at.inCode = at.inCode || supertype != nil && at.in(supertype.Span)
	}
}

func (at *cursorDeclarations) in(span ast.Span) bool {
	return span.Start <= at.offset && at.offset <= span.End
}
