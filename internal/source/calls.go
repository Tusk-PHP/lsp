package sourcectx

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// Callable is a named function or method the document declares.
type Callable struct {
	// Name is where its name is written.
	Name textpos.Range
	// Range is the whole declaration, body included.
	Range textpos.Range
}

// CallSite is where a call names what it calls: the function of a function
// call, the method of a method or static call, the class of `new`, or the
// method a callable array names (`[$this, 'method']`), which is called
// wherever the array is passed.
type CallSite struct {
	// Range is the name, its last segment when it's qualified; for a callable
	// array, the method name inside its quotes.
	Range textpos.Range
	// New says the call is `new Class(…)`, which calls Class's constructor.
	New bool
}

// Callables are the named functions and methods the document declares, in
// source order, so one declared inside another comes after it. Closures and
// arrow functions aren't among them: their calls belong to the declaration
// around them.
func (d *Document) Callables() []Callable {
	var found []Callable
	ast.Walk(d.tree, func(n ast.Node) bool {
		var name *ast.Identifier
		switch n := n.(type) {
		case *ast.FunctionDecl:
			name = n.Name
		case *ast.Method:
			name = n.Name
		}
		if name != nil && name.End > name.Start {
			found = append(found, Callable{Name: d.rangeOf(name.Span), Range: d.rangeOf(n.Bounds())})
		}
		return true
	})
	return found
}

// ClassLike is a class, interface, trait or enum the document declares.
type ClassLike struct {
	FQN string
	// Name is where its name is written; for an anonymous class, its `class`
	// keyword.
	Name textpos.Range
	// Range is the whole declaration, attributes, modifiers and body included.
	Range textpos.Range
}

// ClassLikes are the class-likes the document declares, in source order, so an
// anonymous class comes after the class whose method creates it.
func (d *Document) ClassLikes() []ClassLike {
	var found []ClassLike
	ast.Walk(d.tree, func(n ast.Node) bool {
		var name *ast.Identifier
		switch n := n.(type) {
		case *ast.ClassDecl:
			if name = n.Name; name == nil {
				if anon, ok := d.anonymousClass(n); ok {
					found = append(found, anon)
				}
				return true
			}
		case *ast.InterfaceDecl:
			name = n.Name
		case *ast.TraitDecl:
			name = n.Name
		case *ast.EnumDecl:
			name = n.Name
		}
		if name != nil && name.End > name.Start {
			at := d.rangeOf(name.Span)
			ns := d.file.NamespaceAt(at.Start.Line, at.Start.Character)
			found = append(found, ClassLike{FQN: d.classFQN(ns, name), Name: at, Range: d.rangeOf(n.Bounds())})
		}
		return true
	})
	return found
}

// anonymousClass is decl as the index knows it: of the anonymous classes that
// start inside it, the first, as others are in its arguments or its body.
func (d *Document) anonymousClass(decl *ast.ClassDecl) (ClassLike, bool) {
	var fqn string
	keyword := decl.End
	for i := range d.file.AnonymousClasses {
		c := &d.file.AnonymousClasses[i]
		if at := d.offset(textpos.Position{Line: c.StartLine, Character: c.StartCol}); at >= decl.Start && at < keyword {
			fqn, keyword = c.FullName, at
		}
	}
	name := ast.Span{Start: keyword, End: keyword + uint32(len("class"))}
	return ClassLike{FQN: fqn, Name: d.rangeOf(name), Range: d.rangeOf(decl.Span)}, fqn != ""
}

// CallSites are the calls in the document whose callee is written as a name,
// and the callable arrays, in source order. Calls of a variable or an
// expression (`$f()`, `$this->$name()`) aren't among them.
func (d *Document) CallSites() []CallSite {
	var found []CallSite
	add := func(e ast.Expr, isNew bool) {
		var span ast.Span
		switch e := e.(type) {
		case *ast.ConstFetch:
			span = e.Name.Span
		case *ast.IdentifierExpr:
			span = e.Span
		default:
			return
		}
		if i := strings.LastIndexByte(span.Text(d.source), '\\'); i >= 0 {
			span.Start += uint32(i) + 1
		}
		if span.End > span.Start {
			found = append(found, CallSite{Range: d.rangeOf(span), New: isNew})
		}
	}
	ast.Walk(d.tree, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Call:
			add(n.Callee, false)
		case *ast.MethodCall:
			add(n.Name, false)
		case *ast.StaticCall:
			add(n.Name, false)
		case *ast.New:
			add(n.Class, true)
		}
		return true
	})
	tokens := d.codeTokens()
	for _, tok := range tokens {
		if tok.Kind == token.ConstantString && tok.End-tok.Start > 2 && d.callbackAt(tokens, tok.Start+1, tok.End-1) != nil {
			found = append(found, CallSite{Range: d.rangeOf(ast.Span{Start: tok.Start + 1, End: tok.End - 1})})
		}
	}
	slices.SortFunc(found, func(x, y CallSite) int {
		return cmp.Or(cmp.Compare(x.Range.Start.Line, y.Range.Start.Line), cmp.Compare(x.Range.Start.Character, y.Range.Start.Character))
	})
	return found
}

func (d *Document) rangeOf(span ast.Span) textpos.Range {
	return textpos.Range{Start: d.Position(span.Start), End: d.Position(span.End)}
}
