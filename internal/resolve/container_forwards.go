package resolve

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

// A project often wraps the container: Laravel's Job::resolve($class) returns
// $this->container->make($class). The index records which call a function
// hands its parameter to (symbols.Symbol.Forward), and the container says
// what that call gives for the argument (Engine.ForwardedType).

// orForwarded is rt, what fn declares it returns, or what the container gives
// for the argument fn hands it when rt says nothing of the object: no type,
// mixed or object.
func (r *Resolver) orForwarded(rt ResolvedType, fn *symbols.Symbol, callerFQN string, call *CallSite) ResolvedType {
	fwd := fn.Forward()
	if fwd == nil || call == nil || r.ForwardedType == nil || !saysNothing(rt) {
		return rt
	}
	id := r.forwardedID(fn, fwd, call)
	if id == "" {
		return rt
	}
	given, ok := r.forward(fn, fwd, callerFQN, id)
	if !ok {
		return rt
	}
	given.Nullable = given.Nullable || rt.Nullable
	return given
}

// saysNothing reports whether rt tells nothing of an object's class.
func saysNothing(rt ResolvedType) bool {
	if len(rt.Intersection) > 0 || len(rt.Fields) > 0 {
		return false
	}
	for _, part := range rt.Parts() {
		switch part.FQN {
		case "", "mixed", "object", "null":
		default:
			return false
		}
	}
	return true
}

// forwardedID is the service id or class name a call passes for the parameter
// fn hands on, "" when it isn't a string or a Foo::class written there: a
// variable's class-string<Foo> may name any class below Foo.
func (r *Resolver) forwardedID(fn *symbols.Symbol, fwd *parser.ParamForward, call *CallSite) string {
	param := strings.TrimPrefix(fn.Params[fwd.Param].Name, "$")
	for i, arg := range call.Args {
		if arg.Spread {
			return ""
		}
		if arg.Name != param && (arg.Name != "" || i != fwd.Param) {
			continue
		}
		if id, ok := ast.StringValue(arg.node, arg.tree.src); ok {
			return id
		}
		fetch, ok := arg.node.(*ast.ClassConstFetch)
		if !ok || ClassKeyword(arg.tree.text(fetch.Class)) == "static" {
			return ""
		}
		if class := call.ArgType(arg, nil); class.FQN == "class-string" && len(class.Params) == 1 {
			return class.Params[0].FQN
		}
		return ""
	}
	return fwd.Default
}

// forward gives what the container gives for id when fn, called on callerFQN,
// hands it over, through any other function of the kind on the way.
func (r *Resolver) forward(fn *symbols.Symbol, fwd *parser.ParamForward, callerFQN, id string) (ResolvedType, bool) {
	leave, ok := r.enterGuard("forward "+callerFQN+" "+fn.FQN, false)
	if !ok {
		return ResolvedType{}, false
	}
	defer leave()
	if callerFQN == "" {
		callerFQN = fn.ParentFQN
	}
	cur := r.forwardStart(fn, fwd.Class, callerFQN)
	last := len(fwd.Steps) - 1
	for i := range last {
		member, owner := r.forwardStep(fn, fwd, i, cur)
		if member == nil {
			return ResolvedType{}, false
		}
		if member.Kind == symbols.KindFunction {
			cur = r.FunctionTypeForCall(member, nil, &CallSite{})
		} else {
			cur = r.MemberTypeForCall(member, nil, r.ReceiverFor(owner, member), owner.Params, &CallSite{})
		}
		if cur.IsEmpty() {
			return ResolvedType{}, false
		}
	}

	member, owner := r.forwardStep(fn, fwd, last, cur)
	name := fwd.Steps[last].Name
	if cur.IsEmpty() && member != nil {
		name = member.FQN
	}
	given, ok := r.ForwardedType(cur, name, id)
	if !ok && member != nil {
		given, ok = r.forwardAgain(member, owner, id)
	}
	given.Nullable = given.Nullable || fwd.Nullable
	return given, ok && !given.IsEmpty()
}

// forwardAgain is forward for the function another one hands id to, when it
// is of the same kind and doesn't declare what it returns.
func (r *Resolver) forwardAgain(fn *symbols.Symbol, owner ResolvedType, id string) (ResolvedType, bool) {
	fwd := fn.Forward()
	if fwd == nil || fwd.Param != 0 {
		return ResolvedType{}, false
	}
	callerFQN, declared := "", ResolvedType{}
	if fn.Kind == symbols.KindFunction {
		declared = r.functionTypeForCall(fn, nil, nil)
	} else {
		callerFQN = r.ReceiverFor(owner, fn)
		declared = r.memberTypeForCall(fn, nil, callerFQN, owner.Params, nil)
	}
	if !saysNothing(declared) {
		return ResolvedType{}, false
	}
	given, ok := r.forward(fn, fwd, callerFQN, id)
	given.Nullable = given.Nullable || declared.Nullable
	return given, ok
}

// forwardStep finds the member or function step i of fwd names, where the
// steps before it gave cur, and the type it was found on.
func (r *Resolver) forwardStep(fn *symbols.Symbol, fwd *parser.ParamForward, i int, cur ResolvedType) (*symbols.Symbol, ResolvedType) {
	step := fwd.Steps[i]
	if i == 0 && fwd.Class == "" {
		return r.forwardFunction(fn, step.Name), ResolvedType{}
	}
	access := CallAccess
	if step.Property {
		access = PropertyAccess
	}
	member, owner := r.FindMemberOn(cur, step.Name, access)
	if member == nil && i == 0 && fwd.Class == "$this" {
		// A private member of the class that declares fn.
		return r.FindAccessedMember(fn.ParentFQN, step.Name, access), ResolvedType{FQN: fn.ParentFQN}
	}
	return member, owner
}

// forwardStart is what the call fn hands its parameter to starts on.
func (r *Resolver) forwardStart(fn *symbols.Symbol, class, callerFQN string) ResolvedType {
	switch ClassKeyword(class) {
	case "":
		return ResolvedType{}
	case "$this", "static":
		return ResolvedType{FQN: callerFQN}
	case "self":
		return ResolvedType{FQN: r.classOfMethod(fn, callerFQN)}
	case "parent":
		if sym := r.Index.Lookup(r.classOfMethod(fn, callerFQN)); sym != nil {
			class = sym.Extends()
		}
	}
	return ResolvedType{FQN: class}
}

// classOfMethod is the class self names in fn: the one that declares it, or
// the one called when a trait does.
func (r *Resolver) classOfMethod(fn *symbols.Symbol, callerFQN string) string {
	if owner := r.Index.Lookup(fn.ParentFQN); owner != nil && owner.Kind == symbols.KindTrait {
		return callerFQN
	}
	return fn.ParentFQN
}

func (r *Resolver) forwardFunction(fn *symbols.Symbol, name string) *symbols.Symbol {
	from := fn.FQN
	if fn.ParentFQN != "" {
		from = fn.ParentFQN
	}
	namespace := ""
	if i := strings.LastIndexByte(from, '\\'); i >= 0 {
		namespace = from[:i]
	}
	for _, fqn := range FunctionNamesIn(name, namespace, nil) {
		if sym := r.Index.LookupFold(fqn, isFunction); sym != nil {
			return sym
		}
	}
	return nil
}
