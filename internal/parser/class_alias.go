package parser

import (
	"strings"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

// ClassAliasNode is a class_alias() call whose alias is written out.
type ClassAliasNode struct {
	// Name is the alias, and Target the class it stands for: "" when the call
	// doesn't write that class out.
	Name, Target string
	// Literal is set when a string names Target. StartLine and StartCol are
	// then where the last segment of its name starts.
	Literal             bool
	StartLine, StartCol int
}

func (b *fileNodeBuilder) classAlias(call *ast.Call) (ClassAliasNode, bool) {
	name, _ := b.writtenClass(b.argument(call.Args, 1, "alias"))
	if name == "" {
		return ClassAliasNode{}, false
	}
	alias := ClassAliasNode{Name: name}
	original := b.argument(call.Args, 0, "class")
	if alias.Target, alias.Literal = b.writtenClass(original); alias.Literal {
		short := alias.Target[strings.LastIndexByte(alias.Target, '\\')+1:]
		alias.StartLine, alias.StartCol = b.position(original.Bounds().End - 1 - uint32(len(short)))
	}
	return alias, true
}

// writtenClass is the fully qualified name of the class e writes out, as a
// string (literal is then set) or as Name::class, or "".
func (b *fileNodeBuilder) writtenClass(e ast.Expr) (fqn string, literal bool) {
	switch e := e.(type) {
	case *ast.Literal:
		if e.Kind != token.ConstantString {
			return "", false
		}
		name, ok := lexer.Unquote(b.text(e))
		if name = strings.TrimPrefix(name, `\`); !ok || !isQualifiedName(name) {
			return "", false
		}
		return name, true
	case *ast.ClassConstFetch:
		class, ok := e.Class.(*ast.ConstFetch)
		if !ok || !token.EqualFold(b.text(e.Name), "class") {
			return "", false
		}
		name := b.nameText(class.Name)
		switch token.FoldName(name) {
		case "self", "static", "parent":
			return "", false
		}
		return b.ns.ResolveClassName(name), false
	}
	return "", false
}
