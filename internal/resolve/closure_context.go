package resolve

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

// A closure passed to a call takes what the parameter it's passed for says
// about it: `map(callable(TValue): TMapValue $callback)` types the closure's
// first parameter as the collection's value type, and
// `@param-closure-this Builder $callback` makes $this a Builder inside it.
// This file finds that call and reads the parameter.

// closureCallSite is the call a closure is an argument of.
type closureCallSite struct {
	tree     *syntaxTree
	call     ast.Expr
	receiver ast.Expr   // what's before -> or ::
	op       string     // "->", "::", "new" or "" for a function call
	name     string     // the method, function or class called
	argIndex int        // which positional argument the closure is
	argName  string     // the parameter a named argument is for
	args     []*ast.Arg // all the call's arguments
	arg      *ast.Arg   // the one that is the closure
	// others are the call's arguments with no expression for the closure, nor
	// for the closures after it, which it may help to type.
	others []CallArg
	at     textpos.Position
	static bool // it's a static closure
}

func (r *Resolver) closureCall(lines []string, file *parser.FileNode, start textpos.Position) (closureCallSite, bool) {
	if file == nil {
		return closureCallSite{}, false
	}
	t := r.syntaxTree(lines, file)
	path := t.path(t.offset(start))
	i := len(path) - 1
	static := false
	switch n := path[i].(type) {
	case *ast.Closure:
		static = n.Static
	case *ast.ArrowFunction:
		static = n.Static
	default:
		return closureCallSite{}, false
	}
	// Not an argument: whether it's static is all there is to say.
	unpassed := closureCallSite{static: static}
	if i < 3 {
		return unpassed, false
	}
	arg, isArg := path[i-1].(*ast.Arg)
	list, isList := path[i-2].(*ast.ArgList)
	if !isArg || !isList {
		return unpassed, false
	}
	k := slices.Index(list.Args, arg)
	line, col := t.lines.Position(list.Start)
	site := closureCallSite{tree: t, static: static, argIndex: k, args: list.Args, arg: arg, others: t.argsBesidesClosure(list, k), at: textpos.Position{Line: line, Character: col}}
	if arg.Name != nil {
		site.argName = t.text(arg.Name)
	}
	site.call, _ = path[i-3].(ast.Expr)
	switch call := path[i-3].(type) {
	case *ast.MethodCall:
		site.receiver, site.op, site.name = call.Object, "->", t.text(call.Name)
	case *ast.StaticCall:
		site.receiver, site.op, site.name = call.Class, "::", t.text(call.Name)
	case *ast.New:
		name, named := call.Class.(*ast.ConstFetch)
		if !named {
			return unpassed, false
		}
		site.op, site.name = "new", t.text(name)
	case *ast.Call:
		name, named := call.Callee.(*ast.ConstFetch)
		if !named {
			return unpassed, false
		}
		site.name = t.text(name)
	default:
		return unpassed, false
	}
	return site, true
}

// argsBesidesClosure are the arguments in list, without the expression of the
// closure at index k and of any closure after it.
func (t *syntaxTree) argsBesidesClosure(list *ast.ArgList, k int) []CallArg {
	args := t.callArgList(list)
	for i := k; i < len(args); i++ {
		switch args[i].node.(type) {
		case *ast.Closure, *ast.ArrowFunction:
			args[i].node = nil
		}
	}
	return args
}

// calleeForClosure works out the method, function or constructor a closure
// is passed to, with the receiver type the call is made on.
func (r *Resolver) calleeForClosure(site closureCallSite, lines []string, file *parser.FileNode) (member *symbols.Symbol, receiver ResolvedType, ok bool) {
	if r.Index == nil {
		return nil, ResolvedType{}, false
	}
	switch site.op {
	case "->", "::":
		ctx := ExprContext{Lines: lines, Pos: site.at, File: file}
		rt := r.receiverType(site.tree, site.receiver, ctx)
		if rt.IsEmpty() {
			return nil, ResolvedType{}, false
		}
		m := r.FindAccessedMember(rt.MemberOwner(), site.name, CallAccess)
		if m == nil {
			return nil, ResolvedType{}, false
		}
		return m, rt, true
	case "new":
		fqn, isKeyword := r.ClassKeywordFQN(site.name, site.at, file)
		if !isKeyword {
			fqn = r.ResolveClassName(site.name, file)
		}
		m := r.FindMember(fqn, "__construct")
		if m == nil {
			return nil, ResolvedType{}, false
		}
		return m, ResolvedType{FQN: fqn}, true
	default:
		fn := r.CalledFunction(site.name, file.NamespaceAt(site.at.Line, site.at.Character))
		if fn == nil {
			return nil, ResolvedType{}, false
		}
		return fn, ResolvedType{}, true
	}
}

// closureExpectations returns the expected type of a closure, from the call
// it's passed to.
func (r *Resolver) closureExpectations(closure *scope.Scope, lines []string, file *parser.FileNode) (expected ResolvedType, ok bool) {
	if closure == nil || closure.Kind != scope.ScopeClosure {
		return ResolvedType{}, false
	}
	// Every parameter in a closure asks the same question: answer
	// it once per closure while the file doesn't change.
	m := r.closureContext(closure, lines, file)
	return m.expected, m.ok
}

// closureContext is what the call closure is passed to tells about it,
// worked out once per closure while the file doesn't change.
func (r *Resolver) closureContext(closure *scope.Scope, lines []string, file *parser.FileNode) closureMemo {
	if m, found := r.closureMemoGet(lines, closure); found {
		return m
	}
	m := r.computeClosureExpectations(closure, lines, file)
	r.closureMemoPut(lines, closure, m)
	return m
}

// closureMemo is what closureExpectations found for one closure: the
// expected type when ok, $this when something says it, and the callee and its receiver whenever
// the call was found.
type closureMemo struct {
	expected, this ResolvedType
	ok             bool // the parameter it's passed for was found
	callee         *symbols.Symbol
	receiver       ResolvedType
	// called is set when the closure is passed to a call whose callee was
	// found, or to a function, whose name is function.
	called   bool
	function string
	static   bool // it's a static closure, which has no $this
	args     []*ast.Arg
	arg      *ast.Arg
}

// closureMemoKey names a closure, and the file it's in for a request whose
// answers depend on that (uriOf).
type closureMemoKey struct {
	closure *scope.Scope
	uri     string
}

func (r *Resolver) closureMemoGet(lines []string, closure *scope.Scope) (closureMemo, bool) {
	f := r.fileOfLines(lines)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closureMemos.get(r.generation(), closureMemoKey{closure, r.memoURI(f)})
}

func (r *Resolver) closureMemoPut(lines []string, closure *scope.Scope, m closureMemo) {
	f := r.fileOfLines(lines)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closureMemos.put(r.generation(), closureMemoKey{closure, r.memoURI(f)}, m, maxClosureMemos)
}

func (r *Resolver) computeClosureExpectations(closure *scope.Scope, lines []string, file *parser.FileNode) closureMemo {
	key := "closure|" + itoa(closure.Range.Start.Line) + ":" + itoa(closure.Range.Start.Character)
	exit, entered := r.enterResolution(key)
	if !entered {
		return closureMemo{}
	}
	defer exit()

	site, found := r.closureCall(lines, file, closure.Range.Start)
	if !found {
		return closureMemo{static: site.static}
	}
	call := closureMemo{args: site.args, arg: site.arg, static: site.static}
	if site.op == "" {
		call.called, call.function = true, site.name
	}
	member, receiver, found := r.calleeForClosure(site, lines, file)
	bound := r.frameworkThis(site, member, lines, file)
	call.this = bound
	if !found {
		return call
	}
	call.callee, call.receiver, call.called = member, receiver, true
	doc := r.parseDoc(member.DocComment)
	params := r.paramPatterns(member, doc)
	idx := -1
	for i, p := range params {
		if site.argName != "" && strings.TrimPrefix(p.name, "$") == site.argName {
			idx = i
			break
		}
	}
	if site.argName == "" {
		idx = site.argIndex
		if idx >= len(params) && len(params) > 0 && params[len(params)-1].variadic {
			idx = len(params) - 1
		}
	}
	if idx < 0 || idx >= len(params) {
		return call
	}

	owner := member.ParentFQN
	if member.Kind == symbols.KindFunction {
		owner = member.FQN
	}
	var subst map[string]ResolvedType
	if member.Kind == symbols.KindMethod {
		staticFQN := r.ReceiverFor(receiver, member)
		subst = r.classSubst(member.ParentFQN, staticFQN, receiver.Params)
	}
	if len(member.Templates()) > 0 && len(site.others) > 1 {
		ctx := ExprContext{Lines: lines, Pos: site.at, File: file}
		bound := r.bindCallTemplates(append([]paramPattern(nil), params...), r.callSite(site.others, ctx), subst, owner, file, templateGroup{member.Templates(), owner})
		if subst == nil {
			subst = make(map[string]ResolvedType, len(bound))
		}
		for k, v := range bound {
			subst[k] = v
		}
	}
	subst = r.fillUnbound(subst, member.Templates(), owner, file)
	subst = r.fillUnbound(subst, r.templatesOf(member.ParentFQN), owner, file)
	env := typeEnv{subst: subst, static: receiver, owner: owner, file: file}
	call.expected = r.applyEnv(params[idx].pattern, env)
	for _, ct := range doc.ClosureThis {
		if ct.Name == params[idx].name && bound.IsEmpty() {
			call.this = r.applyEnv(r.parseType(ct.Type), env)
		}
	}
	call.ok = true
	return call
}

// frameworkThis asks Engine.ClosureThis what $this is in the closure passed
// to the call at site.
func (r *Resolver) frameworkThis(site closureCallSite, callee *symbols.Symbol, lines []string, file *parser.FileNode) ResolvedType {
	uri := r.uriOf(r.fileOfLines(lines))
	if r.ClosureThis == nil || uri == "" {
		return ResolvedType{}
	}
	return r.ClosureThis(r, ClosureThisSite{URI: uri, File: file, Call: site.call, Callee: callee, Source: site.tree.src})
}

// closureParamIndex returns which parameter of its closure a binding is.
func closureParamIndex(param *scope.Binding) int {
	n := 0
	for _, b := range param.Scope.Bindings {
		if b.Kind != scope.BindingParameter {
			continue
		}
		if b == param {
			return n
		}
		n++
	}
	return -1
}

// callableSignature returns the callable(…) or Closure(…) signature in rt.
func callableSignature(rt ResolvedType) *CallableType {
	for _, p := range rt.Parts() {
		if p.Callable != nil {
			return p.Callable
		}
	}
	return nil
}

// InvokeType is what calling a value of type rt gives: a Closure(…): T's T,
// or what an object's __invoke() returns.
func (r *Resolver) InvokeType(rt ResolvedType) ResolvedType {
	if sig := callableSignature(rt); sig != nil {
		if sig.Return != nil {
			return *sig.Return
		}
		return ResolvedType{}
	}
	// A Closure without a signature: its stubbed __invoke says only mixed.
	if rt.FQN != "" && rt.FQN != "Closure" && !IsBuiltinTypeName(rt.FQN) && r.Index != nil {
		if m := r.FindAccessedMember(rt.FQN, "__invoke", CallAccess); m != nil {
			return r.MemberTypeForCall(m, nil, rt.FQN, rt.Params, nil)
		}
	}
	return ResolvedType{}
}
