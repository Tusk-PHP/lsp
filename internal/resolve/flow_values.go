package resolve

import (
	"slices"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// Two kinds of write give a value made of other writes to the same variable:
// `$n += 1`, of the ones that reach it, and `static $n = 0;`, which also starts
// with whatever an earlier call left in $n. They may depend on each other in a
// circle, as two `+=` in a loop do, so they're worked out together: each starts
// with no value, and gets what its operands give until nothing changes.

const (
	// maxEveryWrite bounds the writes everyWriteType types for one variable.
	maxEveryWrite = 256
	// maxEveryType bounds the different types it gives: past it, the union
	// says nothing useful about the variable.
	maxEveryType = 8
	// everyWrite is the varMemoKey.rebind of the type it gives.
	everyWrite = -3
)

// flowValue is a value being worked out: a type, unknown, or neither while
// nothing has reached it yet.
type flowValue struct {
	t       ResolvedType
	unknown bool
}

func (v flowValue) none() bool { return !v.unknown && v.t.IsEmpty() && !v.t.Nullable }

func (v flowValue) join(o flowValue) flowValue {
	if v.unknown || o.unknown {
		return flowValue{unknown: true}
	}
	return flowValue{t: MakeUnion([]ResolvedType{v.t, o.t}, false)}
}

func (v flowValue) same(o flowValue) bool {
	return v.unknown == o.unknown && v.t.Nullable == o.t.Nullable && v.t.FullString() == o.t.FullString()
}

func knownOrNot(rt ResolvedType) flowValue {
	return flowValue{t: rt, unknown: rt.IsEmpty() && !rt.Nullable}
}

// flowStep is one of the writes worked out together.
type flowStep struct {
	write   int
	assign  *ast.Assign      // nil for a static declaration
	pos     textpos.Position // where the variable is read for it
	base    flowValue        // what the writes outside the group give
	from    []int            // the writes in it that reach pos
	operand ResolvedType     // the right-hand side
	out     flowValue
}

// derivedWrite returns the assignment of a compound write w of b, or nil when w
// is its `static` declaration; ok is false for any other write, `.=` too, which
// gives a string whatever the variable had, and a static with an `@var`.
func (r *Resolver) derivedWrite(t *syntaxTree, b *scope.Binding, w int) (assign *ast.Assign, ok bool) {
	if w == scope.DeclWrite {
		return nil, b.Static && r.staticDocType(t, b) == ""
	}
	if !b.Rebinds[w].Compound {
		return nil, false
	}
	a, _ := t.assignmentAt(t.offset(b.Rebinds[w].At), b.Name)
	assign, ok = a.value.(*ast.Assign)
	return assign, ok && assign.Op != token.ConcatEqual
}

// derivedValue is the value of a write derivedWrite knows, worked out with
// those it depends on. An empty type is one that isn't known.
func (r *Resolver) derivedValue(lines []string, file *parser.FileNode, b *scope.Binding, w int) ResolvedType {
	tree := r.syntaxTree(lines, file)
	cutsBefore := r.cuts
	at := map[int]int{w: 0} // write → its place in steps
	steps := []flowStep{{write: w}}
	for i := 0; i < len(steps); i++ {
		s := steps[i]
		s.assign, _ = r.derivedWrite(tree, b, s.write)
		for _, o := range r.derivedFrom(lines, file, b, &s) {
			if s.base.unknown {
				break
			}
			if _, derived := r.derivedWrite(tree, b, o); !derived {
				s.base = s.base.join(knownOrNot(r.writeValueType(b.Name, lines, file, b, o)))
				continue
			}
			s.from = append(s.from, o)
			if _, seen := at[o]; !seen {
				at[o] = len(steps)
				steps = append(steps, flowStep{write: o})
			}
		}
		steps[i] = s
	}

	// Each round but the last adds a type to at least one of the steps. The
	// bound is for a narrowing that would take one away again.
	for changed, rounds := true, 0; changed; rounds++ {
		if rounds > maxEveryType*len(steps) {
			return ResolvedType{}
		}
		changed = false
		for i := range steps {
			s := &steps[i]
			in := s.base
			for _, o := range s.from {
				in = in.join(steps[at[o]].out)
			}
			out := r.stepValue(lines, file, b, tree, s, in)
			if !out.same(s.out) {
				s.out, changed = out, true
			}
		}
	}
	if r.cuts == cutsBefore {
		for _, s := range steps {
			r.varMemoPut(lines, varMemoKey{binding: b, rebind: s.write, holds: true, onWrite: true}, s.out.t)
		}
	}
	return steps[0].out.t
}

// derivedFrom fills in where s reads the variable, its right-hand side and
// what it has without any other write, and returns the writes it depends on.
func (r *Resolver) derivedFrom(lines []string, file *parser.FileNode, b *scope.Binding, s *flowStep) []int {
	if s.assign == nil {
		s.base = knownOrNot(r.staticDefault(lines, file, b))
		if len(b.Rebinds) > maxEveryWrite {
			s.base = flowValue{unknown: true}
		}
		return everyWriteOf(b)[1:]
	}
	s.pos = b.Site(s.write).RHS
	s.operand = r.typeOf(r.syntaxTree(lines, file), s.assign.Value, nil, ExprContext{Lines: lines, Pos: s.pos, File: file})
	reach := r.scopeDocument(lines).ReachingWrites(b, s.pos)
	if !reach.TooMany {
		s.base.unknown = len(reach.Writes) == 0
		return reach.Writes
	}
	s.base.unknown = len(b.Rebinds) > maxEveryWrite
	return everyWriteOf(b)
}

func (r *Resolver) stepValue(lines []string, file *parser.FileNode, b *scope.Binding, tree *syntaxTree, s *flowStep, in flowValue) flowValue {
	if s.assign == nil || in.none() {
		return in
	}
	// A test before the write may say more, also about an unknown value.
	if in.unknown {
		in.t = ResolvedType{}
	}
	return knownOrNot(compoundType(tree, s.assign, r.narrowVariable(b.Name, in.t, lines, s.pos, file), s.operand))
}

// staticDocType is the type the `@var` of a static variable's declaration gives.
func (r *Resolver) staticDocType(t *syntaxTree, b *scope.Binding) string {
	return r.docVarType(t, t.statics[t.offset(b.Decl.Start)], b.Name, true)
}

// staticDefault is the value a static variable has on the first call.
func (r *Resolver) staticDefault(lines []string, file *parser.FileNode, b *scope.Binding) ResolvedType {
	t := r.syntaxTree(lines, file)
	a, ok := t.assignmentAt(t.offset(b.Decl.Start), b.Name)
	if !ok {
		return ResolvedType{FQN: "null"}
	}
	rt := r.typeOf(t, a.value, nil, ExprContext{Lines: lines, Pos: b.Site(scope.DeclWrite).RHS, File: file})
	return rt.generalized()
}

// compoundType is the type of `$x op= value` for the types of $x and value. An
// array stays the array it is with `+=`, which only adds to it.
func compoundType(t *syntaxTree, a *ast.Assign, target, value ResolvedType) ResolvedType {
	if a.Op == token.PlusEqual && scalarsOf(target) == parser.ScalarArray {
		if value.IsEmpty() || scalarsOf(value) == parser.ScalarArray {
			return target
		}
		return ResolvedType{}
	}
	e := &ast.Binary{Op: compoundOperators[a.Op], Left: a.Target, Right: a.Value}
	return scalarsType(parser.OperatorType(e, t.src, func(operand ast.Expr) parser.Scalars {
		if operand == a.Target {
			return scalarsOf(target)
		}
		return scalarsOf(value)
	}))
}

var compoundOperators = map[token.Kind]token.Kind{
	token.PlusEqual:       token.Plus,
	token.MinusEqual:      token.Minus,
	token.MulEqual:        token.Asterisk,
	token.DivEqual:        token.Slash,
	token.ModEqual:        token.Percent,
	token.PowEqual:        token.Pow,
	token.AndEqual:        token.Ampersand,
	token.OrEqual:         token.BitwiseOr,
	token.XorEqual:        token.BitwiseXor,
	token.ShiftLeftEqual:  token.ShiftLeft,
	token.ShiftRightEqual: token.ShiftRight,
}

func everyWriteOf(b *scope.Binding) []int {
	writes := make([]int, 0, len(b.Rebinds)+1)
	writes = append(writes, scope.DeclWrite)
	for w := range b.Rebinds {
		writes = append(writes, w)
	}
	return writes
}

// everyWriteType is the type of a variable at a read too many writes may
// reach to follow them: the union of what every write to it gives, wherever it
// is. It's unknown when one of them is, or when there are too many types.
func (r *Resolver) everyWriteType(varName string, lines []string, file *parser.FileNode, b *scope.Binding) ResolvedType {
	if len(b.Rebinds) > maxEveryWrite {
		return ResolvedType{}
	}
	key := varMemoKey{binding: b, rebind: everyWrite}
	if rt, ok := r.varMemoGet(lines, key); ok {
		return rt
	}
	cutsBefore := r.cuts
	var out ResolvedType
	var parts []ResolvedType
	for _, w := range everyWriteOf(b) {
		rt := r.writeValueType(varName, lines, file, b, w).generalized()
		if slices.ContainsFunc(parts, func(p ResolvedType) bool { return p.Nullable == rt.Nullable && p.FullString() == rt.FullString() }) {
			continue
		}
		if parts = append(parts, rt); rt.IsEmpty() && !rt.Nullable || len(parts) > maxEveryType {
			parts = nil
			break
		}
	}
	if len(parts) > 0 {
		out = MakeUnion(parts, false)
	}
	if r.cuts == cutsBefore {
		r.varMemoPut(lines, key, out)
	}
	return out
}
