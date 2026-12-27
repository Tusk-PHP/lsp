package livewire

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// Passed is a variable a component gives its view.
type Passed struct {
	Name string
	// Key is where it is named, without quotes, and Value what it is.
	Key, Value blade.Span
}

// WithData returns what the with() of a component gives its view: the arrays
// its method returns, or those Volt's `with()` is called with. src is the
// file the class is in, which may be the view itself.
func WithData(src, class string) []Passed {
	if !strings.Contains(src, "with(") {
		return nil
	}
	if strings.HasPrefix(strings.TrimLeft(src, " \t\r\n"), "<?php") {
		src, _ = phpBlock(src)
	}
	file := parsePHP(src)
	r := passedReader{src: src}
	for _, stmt := range file.tree.Stmts {
		if s, ok := stmt.(*ast.ExprStmt); ok {
			if call, ok := s.Expr.(*ast.Call); ok {
				if name, ok := file.voltFunction(call); ok && name == "with" && call.Args != nil {
					r.volt(call.Args)
				}
			}
		}
	}
	ast.Walk(file.tree, func(n ast.Node) bool {
		decl, ok := n.(*ast.ClassDecl)
		if !ok {
			return true
		}
		if file.declared(decl.Name, decl.Bounds()) != class {
			return true
		}
		for _, m := range decl.Members {
			if m, ok := m.(*ast.Method); ok && m.Name != nil && m.Body != nil && token.EqualFold(m.Name.Text(src), "with") {
				r.returned(m.Body)
			}
		}
		return false
	})
	return r.found
}

type passedReader struct {
	src   string
	found []Passed
}

// volt reads the arguments of Volt's with(): `with('a', 1)`,
// `with(['a' => 1])`, `with(a: 1)` or a closure that returns an array.
func (r *passedReader) volt(args *ast.ArgList) {
	for i, a := range args.Args {
		switch {
		case a.Name != nil:
			r.add(r.src[a.Name.Start:a.Name.End], blade.Span{Start: int(a.Name.Start), End: int(a.Name.End)}, a.Value)
		case i == 0 && len(args.Args) > 1:
			r.keyed(a.Value, args.Args[1].Value)
		case i == 0:
			r.given(a.Value)
		}
	}
}

// given reads an array, or what a closure returns.
func (r *passedReader) given(e ast.Expr) {
	switch e := e.(type) {
	case *ast.ArrowFunction:
		r.given(e.Body)
	case *ast.Closure:
		if e.Body != nil {
			r.returned(e.Body)
		}
	case *ast.Array:
		for _, it := range e.Items {
			if it != nil && it.Key != nil {
				r.keyed(it.Key, it.Value)
			}
		}
	}
}

func (r *passedReader) returned(body *ast.Block) { returned(body, r.given) }

func (r *passedReader) keyed(key, value ast.Expr) {
	if name, ok := ast.StringValue(key, r.src); ok {
		span := key.Bounds()
		r.add(name, blade.Span{Start: int(span.Start) + 1, End: int(span.End) - 1}, value)
	}
}

func (r *passedReader) add(name string, key blade.Span, value ast.Expr) {
	if fn, ok := value.(*ast.ArrowFunction); ok {
		value = fn.Body // Volt calls it
	}
	if value == nil || !parser.IsIdentifier(name) {
		return
	}
	span := value.Bounds()
	r.found = append(r.found, Passed{Name: name, Key: key, Value: blade.Span{Start: int(span.Start), End: int(span.End)}})
}

// Uploads returns the properties the file inputs of a view are bound to, by
// name: `<input type="file" wire:model="photo">`. It is true for one that
// takes several files.
func Uploads(view string) map[string]bool {
	if !strings.Contains(view, "wire:model") || !strings.Contains(view, "file") {
		return nil
	}
	nodes := blade.Parse(view)
	var found map[string]bool
	var tag blade.Span
	var model string
	var file, multiple bool
	done := func() {
		if file && parser.IsIdentifier(model) {
			if found == nil {
				found = map[string]bool{}
			}
			found[model] = found[model] || multiple
		}
	}
	attributes(view, nodes, len(view), func(a attribute) bool {
		if a.tag != tag {
			done()
			tag, model, file, multiple = a.tag, "", false, false
		}
		value := view[a.value.Start:a.value.End]
		switch name := view[a.name.Start:a.name.End]; {
		case name == "type":
			file = value == "file"
		case name == "multiple":
			multiple = true
		case a.hasValue && (name == "wire:model" || strings.HasPrefix(name, "wire:model.")):
			model = value
		}
		return true
	})
	done()
	return found
}

// UploadType returns the type of a property files are uploaded to, which
// declares typ: the files Livewire puts there, when it says nothing more.
func UploadType(m *symbols.Symbol, typ resolve.ResolvedType, several bool) resolve.ResolvedType {
	file := resolve.ResolvedType{FQN: uploadedFile}
	switch {
	case several && (untyped(m) || typ.FQN == "array" && len(typ.Params) == 0 && len(typ.Fields) == 0):
		return resolve.ResolvedType{FQN: "array", Params: []resolve.ResolvedType{{FQN: "int"}, file}}
	case !several && untyped(m):
		file.Nullable = true
		return file
	}
	return typ
}
