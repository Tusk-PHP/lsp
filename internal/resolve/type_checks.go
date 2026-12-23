package resolve

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// PHP's type-checking functions, is_string() and the like, say what kinds of
// value the variable they test holds. A part of its type can pass always, as
// int does is_numeric(), sometimes, as string does, or never.

// valueKinds is a set of the kinds of value PHP has: the scalars, null and
// array of parser.Scalars, objects and resources.
type valueKinds = parser.Scalars

const (
	kindObject   valueKinds = 1 << 6
	kindResource valueKinds = 1 << 7

	kindScalar   = parser.ScalarInt | parser.ScalarFloat | parser.ScalarString | parser.ScalarBool
	kindCallable = parser.ScalarString | parser.ScalarArray | kindObject
	kindIterable = parser.ScalarArray | kindObject
)

// typeCheck is what one of PHP's type-checking functions tests.
type typeCheck struct {
	always    valueKinds // the kinds that always pass
	sometimes valueKinds // the kinds some values of pass: "12" is numeric, "a" isn't
	// passes are the types of a sometimes kind that always pass.
	passes []string
	// typ is what passes, for a value nothing was known about.
	typ ResolvedType
}

// typeChecks are the functions that narrow the variable they test, by their
// lowercase name.
var typeChecks = map[string]typeCheck{
	"is_string":   {always: parser.ScalarString, typ: ResolvedType{FQN: "string"}},
	"is_int":      {always: parser.ScalarInt, typ: ResolvedType{FQN: "int"}},
	"is_integer":  {always: parser.ScalarInt, typ: ResolvedType{FQN: "int"}},
	"is_long":     {always: parser.ScalarInt, typ: ResolvedType{FQN: "int"}},
	"is_float":    {always: parser.ScalarFloat, typ: ResolvedType{FQN: "float"}},
	"is_double":   {always: parser.ScalarFloat, typ: ResolvedType{FQN: "float"}},
	"is_bool":     {always: parser.ScalarBool, typ: ResolvedType{FQN: "bool"}},
	"is_array":    {always: parser.ScalarArray, typ: ResolvedType{FQN: "array"}},
	"is_null":     {always: parser.ScalarNull, typ: ResolvedType{Nullable: true}},
	"is_object":   {always: kindObject, typ: ResolvedType{FQN: "object"}},
	"is_scalar":   {always: kindScalar, typ: unionOfNames("int", "float", "string", "bool")},
	"is_numeric":  {always: parser.ScalarInt | parser.ScalarFloat, sometimes: parser.ScalarString, passes: []string{"numeric", "numeric-string"}, typ: unionOfNames("int", "float", "string")},
	"is_callable": {sometimes: kindCallable, passes: []string{"callable", "callable-string", "Closure"}, typ: ResolvedType{FQN: "callable"}},
	"is_iterable": {always: parser.ScalarArray, sometimes: kindObject, passes: []string{"iterable", "Traversable"}, typ: ResolvedType{FQN: "iterable"}},
	"is_countable": {always: parser.ScalarArray, sometimes: kindObject, passes: []string{"Countable"},
		typ: unionOfNames("array", "Countable")},
}

func unionOfNames(names ...string) ResolvedType {
	parts := make([]ResolvedType, len(names))
	for i, name := range names {
		parts[i] = ResolvedType{FQN: name}
	}
	return MakeUnion(parts, false)
}

// typeCheckOf is what a call checks about the variable, when it's one of
// PHP's type-checking functions given that variable alone: is_callable()'s
// other arguments change what it answers.
func (n narrowing) typeCheckOf(call *ast.Call) (typeCheck, bool) {
	name, ok := call.Callee.(*ast.ConstFetch)
	if !ok || len(call.Args.Args) != 1 {
		return typeCheck{}, false
	}
	arg := call.Args.Args[0]
	if arg.Unpack || arg.Value == nil || !n.isVar(arg.Value) {
		return typeCheck{}, false
	}
	check, ok := typeChecks[token.FoldName(strings.TrimPrefix(n.t.text(name), "\\"))]
	if !ok {
		return typeCheck{}, false
	}
	// The namespace may have a function of that name, or import one.
	fn := n.r.CalledFunction(n.t.text(name), n.t.namespaceAt(n.file, name))
	return check, fn == nil || !strings.Contains(fn.FQN, "\\")
}

// applyIsset narrows by isset(): each variable it's given isn't null where it
// holds. Where it doesn't, one of them is null, so only a lone one is known.
func (n narrowing) applyIsset(t ResolvedType, c *ast.Isset, value bool) ResolvedType {
	null := ResolvedType{Nullable: true}
	switch {
	case !slices.ContainsFunc(c.Vars, n.isVar):
		return t
	case value:
		return n.r.removeType(t, null)
	case len(c.Vars) == 1:
		return null
	}
	return t
}

// narrowTypeCheck is what t becomes where a type check of the variable is
// value. A part that may or may not pass stays as it is on both sides.
func (r *Resolver) narrowTypeCheck(t ResolvedType, check typeCheck, value bool) ResolvedType {
	t = r.splitWrittenUnion(t)
	if value && t.IsEmpty() && !t.Nullable {
		return check.typ
	}
	parts := t.Parts()
	kept := make([]ResolvedType, 0, len(parts)+1)
	unread := false // a part that can be anything
	var known valueKinds
	for _, p := range parts {
		kinds := r.kindsOf(p)
		switch {
		case kinds == 0 && (!value || check.always&kindObject != 0 && !IsBuiltinTypeName(p.FQN)):
			kept = append(kept, p)
		case kinds == 0:
			unread = true
		default:
			if left := r.checkedPart(p, kinds, check, value); !left.IsEmpty() {
				kept = append(kept, left)
				known |= kinds
			}
		}
	}
	if unread && (check.always|check.sometimes)&^known != 0 {
		kept = append(kept, check.typ)
	}
	nullable := t.Nullable && (check.always&parser.ScalarNull != 0) == value
	if len(kept) == 0 && !nullable {
		if value {
			return check.typ // the declared type is wrong: the check isn't
		}
		return t
	}
	return MakeUnion(kept, nullable)
}

// checkedPart is what's left of one part of a union, of the given kinds,
// where a type check is value: empty when nothing is.
func (r *Resolver) checkedPart(p ResolvedType, kinds valueKinds, check typeCheck, value bool) ResolvedType {
	left := kinds & (check.always | check.sometimes)
	if !value {
		if r.alwaysPasses(p, check) {
			return ResolvedType{}
		}
		left = kinds &^ check.always
	}
	if left == kinds {
		return p
	}
	return partOfKinds(p, left)
}

func (r *Resolver) alwaysPasses(p ResolvedType, check typeCheck) bool {
	for _, name := range check.passes {
		if token.EqualFold(p.FQN, name) || !IsBuiltinTypeName(p.FQN) && r.Index.IsSubtypeOf(p.FQN, name) {
			return true
		}
	}
	if check.sometimes != kindCallable || IsBuiltinTypeName(p.FQN) {
		return false
	}
	invoke, _ := r.FindMemberOn(p, "__invoke", CallAccess)
	return invoke != nil
}

// kindsOf is the kinds of value a part of a union can hold, or 0 when it can
// be any or that isn't known: mixed, a type such as key-of<T>, or a name with
// no namespace that isn't a class the index has, which may be a template's.
func (r *Resolver) kindsOf(p ResolvedType) valueKinds {
	if len(p.Intersection) > 0 {
		var kinds valueKinds
		for _, part := range p.Intersection {
			switch k := r.kindsOf(part); {
			case k == 0:
			case kinds == 0:
				kinds = k
			default:
				kinds &= k
			}
		}
		return kinds
	}
	name := token.FoldName(p.FQN)
	switch name {
	case "integer":
		return parser.ScalarInt
	case "double":
		return parser.ScalarFloat
	case "boolean":
		return parser.ScalarBool
	case "number":
		return parser.ScalarInt | parser.ScalarFloat
	case "object", "self", "static", "parent", "$this":
		return kindObject
	case "resource":
		return kindResource
	case "callable":
		return kindCallable
	case "iterable":
		return kindIterable
	}
	if !IsBuiltinTypeName(p.FQN) {
		if !strings.Contains(p.FQN, "\\") && r.Index.Lookup(p.FQN) == nil {
			return 0
		}
		return kindObject
	}
	return parser.ScalarOf(name)
}

// partOfKinds is p, a type of several kinds such as scalar or iterable, with
// only the values of some of them.
func partOfKinds(p ResolvedType, kinds valueKinds) ResolvedType {
	if len(p.Intersection) > 0 && kinds != 0 {
		return p
	}
	name := token.FoldName(p.FQN)
	if name == "callable" && kinds&(kinds-1) != 0 {
		return p // several kinds of callable: no type says which
	}
	parts := make([]ResolvedType, 0, 4)
	for _, scalar := range (kinds & kindScalar).Names() {
		parts = append(parts, ResolvedType{FQN: scalar})
	}
	if kinds&parser.ScalarArray != 0 {
		array := ResolvedType{FQN: "array"}
		if name == "iterable" {
			array.Params = p.Params
		}
		parts = append(parts, array)
	}
	if kinds&kindObject != 0 {
		object := ResolvedType{FQN: "object"}
		if name == "iterable" {
			object = ResolvedType{FQN: "Traversable", Params: p.Params}
		}
		parts = append(parts, object)
	}
	return MakeUnion(parts, false)
}
