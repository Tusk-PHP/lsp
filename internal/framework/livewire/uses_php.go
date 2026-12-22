package livewire

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// A component's class names its own members in strings, which Livewire reads:
// the keys of its rules, `$this->reset('count')`, the methods its listeners
// call. PHPUses finds them.

// keyedByProperty are the properties, and the methods that return the same,
// whose array has properties for keys. A list's items are properties too.
var keyedByProperty = map[string]bool{
	"rules": true, "messages": true, "validationAttributes": true, "queryString": true, "casts": true,
}

// namingCalls are the methods of a component, and of a form object, that take
// properties by name.
var namingCalls = map[string]struct {
	names bool // the first argument is a name, or a list of them
	every bool // so are the others
	keys  int  // the arguments from this one on, less one, are keyed by property; 0 for none
}{
	"reset": {names: true, every: true}, "resetExcept": {names: true, every: true}, "pull": {names: true, every: true},
	"only": {names: true, every: true}, "except": {names: true, every: true},
	"validateOnly": {names: true, keys: 2}, "validate": {keys: 1}, "fill": {keys: 1},
	"resetValidation": {names: true}, "clearValidation": {names: true}, "resetErrorBag": {names: true}, "errorBagExcept": {names: true},
	"addError": {names: true}, "hasProperty": {names: true}, "getPropertyValue": {names: true},
}

// valuesByName are the methods of the same that return values by property.
var valuesByName = map[string]bool{"validate": true, "validateOnly": true, "only": true, "except": true, "all": true, "pull": true}

// PHPUses returns the strings in a PHP file, or in the class a view starts
// with, by which a component's class names a member of its own.
func (v *Views) PHPUses(src string, m Member) []Use {
	file := parser.ParseFile(src, token.Latest)
	r := phpFinder{
		finder: &finder{Views: v, member: m, name: m.Name(), src: src, lines: blade.NewLines(src), found: map[blade.Span]int{}},
		php:    phpSourceOf(src, file),
		file:   file,
		values: map[string][]string{},
	}
	ast.Walk(file.Tree, r.visit)
	return r.uses
}

type phpFinder struct {
	*finder
	php     *phpSource
	file    *parser.FileNode
	classes []openClass // around the node being read, innermost last
	// values are the variables of the method being read that hold values by
	// property, with whose they are.
	values map[string][]string
}

func (r *phpFinder) visit(n ast.Node) bool {
	at := n.Bounds().Start
	for len(r.classes) > 0 && at >= r.classes[len(r.classes)-1].end {
		r.classes = r.classes[:len(r.classes)-1]
	}
	switch n := n.(type) {
	case *ast.ClassDecl:
		r.classes = append(r.classes, openClass{r.php.declared(n.Name, n.Bounds()), n.End})
	case *ast.TraitDecl:
		r.classes = append(r.classes, openClass{r.php.declared(n.Name, n.Bounds()), n.End})
	case *ast.Property:
		for _, g := range n.Attrs {
			for _, a := range g.Attrs {
				if a.Name == nil || a.Args == nil {
					continue
				}
				if name := r.php.className(a.Name.Text(r.src)); !token.EqualFold(name, `Livewire\Attributes\Validate`) && !token.EqualFold(name, `Livewire\Attributes\Rule`) {
					continue
				}
				for _, arg := range a.Args.Args {
					r.keys(r.class(), arg.Value)
				}
			}
		}
	case *ast.PropertyItem:
		if n.Var != nil {
			r.array(strings.TrimPrefix(n.Var.Text(r.src), "$"), n.Default)
		}
	case *ast.Assign:
		if v, ok := n.Target.(*ast.Variable); ok {
			r.values[v.Text(r.src)] = r.valuesOf(n.Value)
		}
	case *ast.ArrayDimFetch:
		for _, class := range r.valuesOf(n.Array) {
			r.string(class, n.Dim, refPath)
		}
	case *ast.Method:
		r.values = map[string][]string{}
		if n.Name != nil && n.Body != nil {
			name := n.Name.Text(r.src)
			if name == "getListeners" {
				name = "listeners"
			}
			returned(n.Body, func(e ast.Expr) { r.array(name, e) })
		}
	case *ast.MethodCall:
		r.call(n)
	}
	return true
}

// returned calls visit with what a method's body returns.
func returned(body *ast.Block, visit func(ast.Expr)) {
	ast.Walk(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Return:
			visit(n.Value)
			return false
		case *ast.Closure, *ast.ClassDecl, *ast.FunctionDecl:
			return false // returns of their own
		}
		return true
	})
}

func (r *phpFinder) class() string {
	if len(r.classes) == 0 {
		return ""
	}
	return r.classes[len(r.classes)-1].name
}

// array reads what one of a class's own arrays names.
func (r *phpFinder) array(name string, e ast.Expr) {
	array, ok := e.(*ast.Array)
	switch {
	case !ok:
	case name == "listeners":
		for _, it := range array.Items {
			if it != nil && it.Key != nil {
				r.string(r.class(), it.Value, refMethod)
			}
		}
	case keyedByProperty[name]:
		r.keys(r.class(), array)
		if name == "queryString" {
			r.list(r.class(), array)
		}
	}
}

func (r *phpFinder) keys(class string, e ast.Expr) {
	if array, ok := e.(*ast.Array); ok {
		for _, it := range array.Items {
			if it != nil {
				r.string(class, it.Key, refPath)
			}
		}
	}
}

// list reads a name, or each in a list of them.
func (r *phpFinder) list(class string, e ast.Expr) {
	array, ok := e.(*ast.Array)
	if !ok {
		r.string(class, e, refPath)
		return
	}
	for _, it := range array.Items {
		if it != nil && it.Key == nil {
			r.string(class, it.Value, refPath)
		}
	}
}

func (r *phpFinder) call(call *ast.MethodCall) {
	takes, ok := namingCalls[ast.MethodName(r.src, call)]
	if !ok || call.Args == nil || !strings.Contains(call.Args.Bounds().Text(r.src), r.name) {
		return
	}
	for _, class := range r.receiver(call.Object) {
		for i, a := range call.Args.Args {
			if takes.names && (i == 0 || takes.every) {
				r.list(class, a.Value)
			}
			if takes.keys > 0 && i >= takes.keys-1 {
				r.keys(class, a.Value)
			}
		}
	}
}

// valuesOf returns the components and form objects whose values by property an
// expression is: `$this->validate()`, or a variable that was given it.
func (r *phpFinder) valuesOf(e ast.Expr) []string {
	switch e := e.(type) {
	case *ast.Variable:
		return r.values[e.Text(r.src)]
	case *ast.MethodCall:
		if valuesByName[ast.MethodName(r.src, e)] {
			return r.receiver(e.Object)
		}
	}
	return nil
}

// receiver returns the components and form objects an expression may be:
// `$this`, a variable or a property. What a call returns isn't followed, as
// each call of a long chain would be typed from its start.
func (r *phpFinder) receiver(e ast.Expr) []string {
	switch e := e.(type) {
	case *ast.Variable:
		if e.Text(r.src) == "$this" {
			return []string{r.class()}
		}
	case *ast.PropertyFetch:
		object := e.Object
		for fetch, ok := object.(*ast.PropertyFetch); ok; fetch, ok = object.(*ast.PropertyFetch) {
			object = fetch.Object
		}
		if _, ok := object.(*ast.Variable); !ok {
			return nil
		}
	default:
		return nil
	}
	return slices.DeleteFunc(slices.Clone(r.Resolver().NodeType(r.file, e).ClassNames()), func(class string) bool {
		sym := r.Index.Lookup(class)
		return sym == nil || !r.isLivewire(sym)
	})
}

// string adds the member where a string names it for a class.
func (r *phpFinder) string(class string, e ast.Expr, kind refKind) {
	at, ok := plainString(e, r.src)
	if !ok || class == "" {
		return
	}
	names := ref{kind: kind, segs: []segment{{span: at, name: r.src[at.Start:at.End]}}}
	if kind == refPath {
		names = stringPath(r.src, at)
	}
	r.owners = []*symbols.Symbol{{FQN: class}}
	r.expression([]ref{names}, nil)
}
