package sourcectx

import (
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// nameRole is what PHP takes the name at the cursor for.
type nameRole int

const (
	// roleUnread is for a word the syntax tree has no name for: a keyword,
	// or code that doesn't parse.
	roleUnread nameRole = iota
	// roleClass is a class's name, as resolve.Resolver.Class reads it.
	roleClass
	// roleFunction is a function's fully qualified name, where it is declared
	// or imported: a called one is NameContext.FunctionCall.
	roleFunction
	// roleMember is a member of the class around the cursor.
	roleMember
	// roleNone names no symbol: a namespace, a label, an argument's name.
	roleNone
	// roleText is a word of a comment, a string or the text around the code.
	roleText
)

// StandaloneSymbol is what the word at the cursor names when it is neither a
// constant (see Constant), a called function nor a member access: a class or
// an import, found where PHP looks for it and nowhere else. A type in a
// PHPDoc tag is a class's name too. A word of any other text is the class or
// constant the code beside it would mean by it, the symbol with that full
// name, or a member of the class around it.
func (c *NameContext) StandaloneSymbol(r *resolve.Resolver) *symbols.Symbol {
	switch c.role {
	case roleClass:
		return r.Class(c.name, c.File)
	case roleUnread:
		return r.Class(c.SymbolText, c.File)
	case roleFunction:
		return r.Function(c.name)
	case roleMember:
		return r.Index.LookupOwnMember(c.EnclosingFQN, c.SymbolText)
	case roleText:
		return c.namedInText(r)
	}
	return nil
}

// MentionedSymbol is StandaloneSymbol, or for a word of a comment or a string
// that names nothing by those rules, the symbol of any namespace with that
// short name. It is a guess, good enough to show or go to but not to rename.
func (c *NameContext) MentionedSymbol(r *resolve.Resolver) *symbols.Symbol {
	if sym := c.StandaloneSymbol(r); sym != nil || c.role != roleText {
		return sym
	}
	if sym := r.Class(c.SymbolText, c.File); sym != nil {
		return sym
	}
	return r.Index.LookupStandalone(c.SymbolText, c.EnclosingFQN)
}

// NamesClass reports whether the word at the cursor is a class's name.
func (c *NameContext) NamesClass() bool {
	return c.role == roleClass
}

func (c *NameContext) namedInText(r *resolve.Resolver) *symbols.Symbol {
	word := c.SymbolText
	name := word
	if c.InString { // a string gives a name in full
		word = strings.TrimPrefix(word, `\`)
		name = `\` + word
	} else if sym := r.Class(name, c.File); sym != nil {
		return sym
	}
	if sym := r.Index.LookupNonConstant(word); sym != nil {
		return sym
	}
	if sym := c.constantNamed(r, name); sym != nil {
		return sym
	}
	return r.Index.LookupOwnMember(c.EnclosingFQN, c.SymbolText)
}

// ReceiverType is the type of what the member at the cursor is reached
// through, and empty for a class written by name (`Box::make()`) that PHP
// wouldn't find. Completion asks resolve.Resolver.ReceiverTypeAt instead, to
// offer the members of a class that isn't imported yet.
func (c *NameContext) ReceiverType(r *resolve.Resolver, source string) resolve.ResolvedType {
	receiver, _, static := ast.MemberAccess(c.Member.Access)
	if class, ok := receiver.(*ast.ConstFetch); ok && static {
		name := class.Bounds().Text(c.File.Source)
		switch resolve.ClassKeyword(name) {
		case "self", "static", "parent":
		default:
			if r.Class(name, c.File) == nil {
				return resolve.ResolvedType{}
			}
		}
	}
	return r.ReceiverTypeAt(source, c.Position, c.File)
}

// readRole notes what the name at the cursor is for when n, which the cursor
// is in, holds it. An outer node is asked before the ones inside it.
func (at *cursorDeclarations) readRole(n ast.Node) {
	switch n := n.(type) {
	case *ast.Namespace:
		if n.Name != nil && at.in(n.Name.Span) {
			at.setRole(roleNone, "")
		}
	case *ast.Use:
		if n.Prefix != nil && at.in(n.Prefix.Span) {
			at.setRole(roleNone, "")
		}
		for _, item := range n.Items {
			switch {
			case item.Name == nil || !at.in(item.Span):
			case at.in(item.Name.Span) || item.Alias != nil && at.in(item.Alias.Span):
				at.readImport(item)
			default: // on a keyword: `as`, or a group item's `function` or `const`
				at.setRole(roleNone, "")
			}
		}
	case *ast.Arg:
		at.nameNothing(n.Name)
	case *ast.Label:
		at.nameNothing(n.Name)
	case *ast.Goto:
		at.nameNothing(n.Label)
	case *ast.Name:
		at.setRole(roleClass, n.Text(at.doc.source))
	case *ast.Identifier:
		at.setRole(roleMember, "")
	}
}

func (at *cursorDeclarations) nameNothing(name *ast.Identifier) {
	if name != nil && at.in(name.Span) {
		at.setRole(roleNone, "")
	}
}

// setRole sets the role unless an outer node, which knows more about the
// names it holds, did.
func (at *cursorDeclarations) setRole(role nameRole, name string) {
	if at.role == roleUnread {
		at.role, at.name = role, name
	}
}

// readImport notes that the cursor is on what item imports, by its full name:
// the group's prefix included.
func (at *cursorDeclarations) readImport(item *ast.UseItem) {
	line, col := at.doc.offsets.Position(item.Name.Start)
	for _, u := range at.ns.Uses {
		if u.StartLine != line || u.StartCol != col {
			continue
		}
		switch item.Kind {
		case token.Const:
			at.constant = `\` + u.FullName
		case token.Function:
			at.setRole(roleFunction, u.FullName)
		default:
			at.setRole(roleClass, `\`+u.FullName)
		}
	}
}

// declareFunction notes that the cursor is on the name of a function's
// declaration.
func (at *cursorDeclarations) declareFunction(name *ast.Identifier) {
	if name != nil && at.in(name.Span) {
		at.setRole(roleFunction, at.doc.classFQN(at.ns, name))
	}
}

// encloseNames notes that the cursor is on a class's own name or on one it
// extends or implements.
func (at *cursorDeclarations) encloseNames(name *ast.Identifier, supertypes ...*ast.Name) {
	if name != nil && at.in(name.Span) {
		at.setRole(roleClass, `\`+at.classFQN)
	}
	for _, supertype := range supertypes {
		if supertype != nil && at.in(supertype.Span) {
			at.setRole(roleClass, supertype.Text(at.doc.source))
		}
	}
}

// textRole is the role of a word at offset that is in no name of the code: of
// a comment or the text around the code, a class's when it is in the type of
// a PHPDoc tag, and roleUnread when it is code.
func (d *Document) textRole(offset uint32) (nameRole, string) {
	tokens := d.Tokens()
	i := sort.Search(len(tokens), func(i int) bool { return tokens[i].End >= offset })
	if i == len(tokens) {
		return roleUnread, ""
	}
	tok := tokens[i]
	switch tok.Kind {
	case token.DocComment:
		role, name := roleText, ""
		symbols.ForEachDocClassName(tok.Text(d.source), func(start, end int, written string) {
			if tok.Start+uint32(start) <= offset && offset <= tok.Start+uint32(end) {
				role, name = roleClass, written
			}
		})
		return role, name
	case token.Comment, token.InlineHTML:
		return roleText, ""
	}
	return roleUnread, ""
}
