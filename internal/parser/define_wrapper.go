package parser

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// definer is a method that hands one of its parameters to define(), as
// plugins write one that defines a constant only once:
//
//	private function define($name, $value) { if (!defined($name)) { define($name, $value); } }
type definer struct {
	name, value paramArg
	// fixed is what it gives every constant, when that isn't a parameter.
	fixed ast.Expr
}

// paramArg is a parameter, by position and by its name without `$`.
type paramArg struct {
	at   int
	name string
}

// enterClass reads the definers of a class, for the calls in its body, and
// returns what goes back to those of the class around it.
func (b *fileNodeBuilder) enterClass(members []ast.Member) (leave func()) {
	outer := b.definers
	b.definers = nil
	if b.callsDefine() {
		for _, m := range members {
			method, ok := m.(*ast.Method)
			if !ok || method.Name == nil || method.Body == nil || len(method.Params) == 0 {
				continue
			}
			if d, ok := b.definerOf(method); ok {
				if b.definers == nil {
					b.definers = map[string]definer{}
				}
				b.definers[token.FoldName(b.text(method.Name))] = d
			}
		}
	}
	return func() { b.definers = outer }
}

// callsDefine is a cheap test of whether the file may call define(), so the
// methods of most are never read for it.
func (b *fileNodeBuilder) callsDefine() bool {
	if b.mayDefine == nil {
		found := strings.Contains(b.src, "define") || strings.Contains(b.src, "DEFINE")
		b.mayDefine = &found
	}
	return *b.mayDefine
}

func (b *fileNodeBuilder) definerOf(method *ast.Method) (d definer, found bool) {
	param := func(e ast.Expr) (paramArg, bool) {
		v, ok := e.(*ast.Variable)
		if !ok {
			return paramArg{}, false
		}
		name := b.text(v)
		i := slices.IndexFunc(method.Params, func(p *ast.Param) bool { return p.Var != nil && b.text(p.Var) == name })
		return paramArg{i, strings.TrimPrefix(name, "$")}, i >= 0 && !b.changes(method.Body, name)
	}
	ast.Walk(method.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FunctionDecl, *ast.ClassDecl, *ast.Closure, *ast.ArrowFunction:
			return false
		case *ast.Call:
			if found || !token.EqualFold(b.globalCallee(n), "define") {
				break
			}
			value := b.argument(n.Args, 1, "value")
			if d.name, found = param(b.argument(n.Args, 0, "constant_name")); !found || value == nil {
				found = false
				break
			}
			var passed bool
			if d.value, passed = param(value); !passed {
				d.fixed = value
			}
		}
		return !found
	})
	return d, found
}

// definedBy reads the constant that a call of a definer of the class it is
// in defines.
func (b *fileNodeBuilder) definedBy(call ast.Expr) (ConstantNode, bool) {
	if b.definers == nil {
		return ConstantNode{}, false
	}
	var args *ast.ArgList
	switch n := call.(type) {
	case *ast.MethodCall:
		if v, ok := n.Object.(*ast.Variable); ok && b.text(v) == "$this" {
			args = n.Args
		}
	case *ast.StaticCall:
		if class, ok := n.Class.(*ast.ConstFetch); ok && (token.EqualFold(b.text(class), "self") || token.EqualFold(b.text(class), "static")) {
			args = n.Args
		}
	}
	d, ok := b.definers[token.FoldName(ast.MethodName(b.src, call))]
	if args == nil || !ok {
		return ConstantNode{}, false
	}
	value := d.fixed
	if value == nil {
		value = b.argument(args, d.value.at, d.value.name)
	}
	return b.defined(b.argument(args, d.name.at, d.name.name), value)
}
