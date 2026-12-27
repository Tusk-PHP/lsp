package parser

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/types"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// ParamForward is what a function's body says of one that only hands a
// parameter on: every return gives what one call gives for the parameter,
// unchanged, or null, as in
//
//	protected function resolve($class) { return $this->container->make($class); }
//
// Which call that is, a container's or another function's of the same kind,
// takes the index to tell.
type ParamForward struct {
	// Class is what the calls start on: $this, or a class name, self,
	// static or parent; empty when Steps starts with a function.
	Class string
	// Steps are the members read from there, the last one the call the
	// parameter is the first argument of. The others take no arguments.
	Steps []ForwardStep
	// Default is the parameter's default value when it's a string, or, with
	// DefaultClass, the class its Foo::class names.
	Default      string
	DefaultClass bool
	// Param is the parameter's position.
	Param int
	// Nullable is set when a return gives null, or ?-> can.
	Nullable bool
}

// ForwardStep is a property or a call without `$`, `->` or `()`.
type ForwardStep struct {
	Name     string
	Property bool
}

// paramForward reads a function's ParamForward, nil when it isn't one or its
// signature already says what it returns.
func (b *fileNodeBuilder) paramForward(params []*ast.Param, ret ast.Type, byRef bool, body *ast.Block) *ParamForward {
	if body == nil || len(params) == 0 || byRef || !b.typeAllows(ret, "mixed", "object") {
		return nil
	}
	f := forwardReader{b: b, params: params}
	ast.Walk(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Return:
			f.failed = f.failed || !f.returns(n.Value)
			return false
		case *ast.FunctionDecl, *ast.ClassDecl, ast.Expr:
			return false
		}
		return !f.failed
	})
	if f.failed || f.found == nil || b.changes(body, b.text(params[f.found.Param].Var)) {
		return nil
	}
	b.forwardDefault(f.found, params[f.found.Param].Default)
	return f.found
}

// typeAllows reports whether t is no type at all or names one of names.
func (b *fileNodeBuilder) typeAllows(t ast.Type, names ...string) bool {
	if t == nil {
		return true
	}
	return slices.ContainsFunc(types.Share(b.typeText(t)).Expr().UnionMembers(), func(part types.TypeExpr) bool {
		return slices.Contains(names, token.FoldName(part.Name))
	})
}

func (b *fileNodeBuilder) forwardDefault(f *ParamForward, def ast.Expr) {
	if value, ok := ast.StringValue(def, b.src); ok {
		f.Default = value
		return
	}
	if fetch, ok := def.(*ast.ClassConstFetch); ok && token.EqualFold(b.text(fetch.Name), "class") {
		if class, ok := fetch.Class.(*ast.ConstFetch); ok {
			f.Default, f.DefaultClass = b.text(class), true
		}
	}
}

type forwardReader struct {
	b        *fileNodeBuilder
	params   []*ast.Param
	found    *ParamForward
	nullable bool
	failed   bool
}

// returns reads one returned value, and reports whether it's null or the
// same call as the values before it.
func (f *forwardReader) returns(e ast.Expr) bool {
	switch n := e.(type) {
	case nil:
		f.setNullable()
		return true
	case *ast.ConstFetch:
		f.setNullable()
		return token.EqualFold(strings.TrimPrefix(f.b.text(n), `\`), "null")
	case *ast.Ternary:
		return n.Then != nil && f.returns(n.Then) && f.returns(n.Else)
	}
	args := callArgs(e)
	if args == nil || len(args.Args) == 0 || args.RestPlaceholder {
		return false
	}
	param := f.param(args.Args[0])
	if param < 0 {
		return false
	}
	next := &ParamForward{Param: param}
	if !f.b.forwardPath(next, e, true) {
		return false
	}
	if f.found == nil {
		next.Nullable = next.Nullable || f.nullable
		f.found = next
		return true
	}
	f.found.Nullable = f.found.Nullable || next.Nullable
	return f.found.Param == param && token.EqualFold(f.found.Class, next.Class) && slices.Equal(f.found.Steps, next.Steps)
}

func (f *forwardReader) setNullable() {
	f.nullable = true
	if f.found != nil {
		f.found.Nullable = true
	}
}

// param is the position of the parameter arg passes as it is, -1 for any
// other argument and for a parameter that can't take a service's name.
func (f *forwardReader) param(arg *ast.Arg) int {
	v, ok := arg.Value.(*ast.Variable)
	if !ok || arg.Name != nil || arg.Unpack || arg.Placeholder {
		return -1
	}
	return slices.IndexFunc(f.params, func(p *ast.Param) bool {
		return p.Var != nil && f.b.text(p.Var) == f.b.text(v) && !p.ByRef && !p.Variadic && f.b.typeAllows(p.Type, "string", "mixed")
	})
}

func callArgs(e ast.Expr) *ast.ArgList {
	switch n := e.(type) {
	case *ast.Call:
		return n.Args
	case *ast.MethodCall:
		return n.Args
	case *ast.StaticCall:
		return n.Args
	}
	return nil
}

// forwardPath reads e, a chain of properties and calls, into f. last is set
// for the call the parameter is passed to, the only one with arguments.
func (b *fileNodeBuilder) forwardPath(f *ParamForward, e ast.Expr, last bool) bool {
	if args := callArgs(e); args != nil && !last && (len(args.Args) > 0 || args.RestPlaceholder) {
		return false
	}
	if v, ok := e.(*ast.Variable); ok {
		f.Class = b.text(v)
		return f.Class == "$this"
	}
	if call, ok := e.(*ast.Call); ok {
		name, ok := call.Callee.(*ast.ConstFetch)
		if ok {
			f.Steps = append(f.Steps, ForwardStep{Name: b.text(name)})
		}
		return ok
	}
	receiver, member, static := ast.MemberAccess(e)
	if receiver == nil {
		return false
	}
	step := ForwardStep{Name: b.text(member), Property: callArgs(e) == nil}
	switch member.(type) {
	case *ast.IdentifierExpr:
		if static && step.Property {
			return false // a constant
		}
	case *ast.Variable:
		if !static || !step.Property {
			return false
		}
		step.Name = step.Name[1:]
	default:
		return false
	}
	switch n := e.(type) {
	case *ast.MethodCall:
		f.Nullable = f.Nullable || n.Nullsafe
	case *ast.PropertyFetch:
		f.Nullable = f.Nullable || n.Nullsafe
	}
	if class, ok := receiver.(*ast.ConstFetch); ok && static {
		f.Class = b.text(class)
	} else if !b.forwardPath(f, receiver, false) {
		return false
	}
	f.Steps = append(f.Steps, step)
	return true
}

// changes reports whether body may give the variable name another value, or
// is a generator's. Passing it to a function that takes it by reference
// isn't seen.
func (b *fileNodeBuilder) changes(body *ast.Block, name string) bool {
	is := func(v *ast.Variable) bool { return v != nil && b.text(v) == name }
	var writes func(target ast.Expr) bool
	writes = func(target ast.Expr) bool {
		switch n := target.(type) {
		case *ast.Variable:
			return is(n)
		case *ast.VariableVariable:
			return true
		case *ast.ArrayDimFetch:
			return writes(n.Array)
		case *ast.List:
			return slices.ContainsFunc(n.Items, func(item *ast.ArrayItem) bool { return item != nil && writes(item.Value) })
		}
		return false
	}
	changed := false
	ast.Walk(body, func(n ast.Node) bool {
		if changed {
			return false
		}
		switch n := n.(type) {
		case *ast.FunctionDecl, *ast.ClassDecl, *ast.ArrowFunction:
			return false
		case *ast.Closure:
			changed = slices.ContainsFunc(n.Uses, func(u *ast.ClosureUse) bool { return u.ByRef && is(u.Var) })
			return false
		case *ast.Yield, *ast.YieldFrom:
			changed = true
		case *ast.Assign:
			changed = writes(n.Target) || n.ByRef && writes(n.Value)
		case *ast.Unary:
			changed = (n.Op == token.Increment || n.Op == token.Decrement) && writes(n.Operand)
		case *ast.Postfix:
			changed = writes(n.Operand)
		case *ast.Foreach:
			changed = writes(n.Key) || writes(n.Value)
		case *ast.Unset:
			changed = slices.ContainsFunc(n.Vars, writes)
		case *ast.Global:
			changed = slices.ContainsFunc(n.Vars, writes)
		case *ast.StaticVar:
			changed = is(n.Var)
		case *ast.Catch:
			changed = is(n.Var)
		}
		return !changed
	})
	return changed
}
