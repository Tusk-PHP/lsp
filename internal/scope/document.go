package scope

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

type ScopeKind string

const (
	ScopeFile     ScopeKind = "file"
	ScopeFunction ScopeKind = "function"
	ScopeMethod   ScopeKind = "method"
	ScopeClosure  ScopeKind = "closure"
)

type BindingKind string

const (
	BindingVariable     BindingKind = "variable"
	BindingParameter    BindingKind = "parameter"
	BindingForeachKey   BindingKind = "foreach-key"
	BindingForeachValue BindingKind = "foreach-value"
	BindingCatch        BindingKind = "catch"
	BindingDestructure  BindingKind = "destructure"
	BindingImport       BindingKind = "import"
	BindingClosureUse   BindingKind = "closure-use"
	// BindingImplicit is a variable first written by something other than an
	// assignment: `$a[] = 1`, an argument the callee may write to, or a
	// closure's `use (&$a)`, which creates it.
	BindingImplicit BindingKind = "implicit"
)

type Scope struct {
	Kind     ScopeKind
	Name     string
	Range    textpos.Range
	ExprBody bool
	// AccessesVariablesByName is set when code in the scope reaches its
	// variables by name ($$name, extract(), compact(), include, eval(), …),
	// so which of them it reads or writes can't be told from the source. An
	// arrow function's also marks the scopes it shares its variables with.
	AccessesVariablesByName bool
	Parent                  *Scope
	Bindings                []*Binding
}

type Binding struct {
	Name  string
	Kind  BindingKind
	Decl  textpos.Range
	Scope *Scope
	// Implicit is set for the $value of a `set` hook that names no parameter.
	// The source doesn't write its declaration, so it can't be renamed; Decl
	// is the hook's `set`.
	Implicit bool
	// Static is set for a variable a `static` statement declares: it starts
	// with what the function's last call left in it.
	Static      bool
	Origin      *Binding
	Assignments []*Assignment
	References  []textpos.Range
	Writes      []textpos.Range // later assignments; Decl is the first
	Rebinds     []Rebind        // the writes that give it a new value, in order
	declEffect  effect          // where the declaration's value is, when it's a write
	declCaught  []string        // the classes a catch declaration catches, as written
}

// Rebind is a write that gives a binding a new value: `$x = …`, `foreach (… as
// $x)`, `[$x] = …`. A parameter given a new value no longer has its declared
// type. `$x ??= …` is one that may not run: it keeps the value when there is
// one.
type Rebind struct {
	At textpos.Position // where the new value is written
	// Until is the end of the block the write is in, a loop's body for a
	// foreach variable. Past it, the binding may have an earlier value.
	Until textpos.Position
	// Conditional is set when the write may not run at all, as the braceless
	// body of `if (…) $x = …;`.
	Conditional bool
	// Compound is set for `$x += …` and the like, whose value is made of the
	// previous one. The variable there is among the binding's References, not
	// its Writes.
	Compound bool
	// Caught lists the classes a `catch (A|B $e)` write catches, as written.
	Caught []string
	block  int // the block Until ends, or -1 outside any
	effect effect
	// afterLabel is set when only the `case` label right before the write makes
	// it Conditional, and alternative when it's in an `if (…): … endif;` or the
	// like, which has no block of its own.
	afterLabel, alternative bool
}

// HoldsAt reports whether the value written here is the binding's value at
// pos, whichever way the code went to get there.
func (r *Rebind) HoldsAt(pos textpos.Position) bool {
	return !r.Conditional && r.takesEffectBy(pos) && !positionBefore(r.Until, pos)
}

// LatestRebindBefore returns the last write before pos that gives the binding a
// new value, or nil.
func (b *Binding) LatestRebindBefore(pos textpos.Position) *Rebind {
	var latest *Rebind
	for i := range b.Rebinds {
		if b.Rebinds[i].takesEffectBy(pos) {
			latest = &b.Rebinds[i]
		}
	}
	return latest
}

func positionBefore(a, b textpos.Position) bool {
	return a.Line < b.Line || (a.Line == b.Line && a.Character < b.Character)
}

type Assignment struct {
	Variable           textpos.Range
	Expression         textpos.Range
	Statement          textpos.Range
	RelativeBraceDepth int
	DirectStatement    bool
}

type Document struct {
	Scopes   []*Scope
	Bindings []*Binding
	// Properties lists `$name` tokens that are class properties rather than
	// variables: declarations, and static accesses such as `self::$name`.
	Properties []textpos.Range
	// Unbound lists the variables used where no binding made before them is
	// visible, `$this` left out.
	Unbound []UnboundVariable
	root    *Scope
	braced  map[textpos.Range]bool
	// The control flow ReachingWrites reads, in the order it appears.
	blocks []block
	jumps  []flowMark
	exits  []exitMark
	labels map[int][]textpos.Position // block → the case labels directly in it, in order
}

func (d *Document) BindingAt(pos textpos.Position) *Binding {
	for _, binding := range d.Bindings {
		if !binding.Implicit && containsPos(binding.Decl, pos) {
			return binding
		}
		for _, ref := range binding.References {
			if containsPos(ref, pos) {
				return binding
			}
		}
		for _, write := range binding.Writes {
			if containsPos(write, pos) {
				return binding
			}
		}
	}
	return nil
}

func (d *Document) ScopeAt(pos textpos.Position) *Scope {
	var best *Scope
	for _, scope := range d.Scopes {
		if !containsPos(scope.Range, pos) {
			continue
		}
		if best == nil || scopeContains(best.Range, scope.Range) {
			best = scope
		}
	}
	return best
}

type Occurrence struct {
	Range  textpos.Range
	Braced bool
}

func (o Occurrence) Spelling(name string) string {
	if o.Braced {
		return strings.TrimPrefix(name, "$")
	}
	return name
}

func (d *Document) Occurrences(binding *Binding) []Occurrence {
	if binding == nil {
		return nil
	}
	root := binding.root()
	var ranges []textpos.Range
	for _, candidate := range d.Bindings {
		if candidate.root() != root {
			continue
		}
		if !candidate.Implicit {
			ranges = append(ranges, candidate.Decl)
		}
		ranges = append(ranges, candidate.References...)
		ranges = append(ranges, candidate.Writes...)
	}
	ranges = dedupeRanges(ranges)
	occurrences := make([]Occurrence, len(ranges))
	for i, rng := range ranges {
		occurrences[i] = Occurrence{Range: rng, Braced: d.braced[rng]}
	}
	return occurrences
}

func (b *Binding) root() *Binding {
	if b == nil {
		return nil
	}
	root := b
	for root.Origin != nil {
		root = root.Origin
	}
	return root
}

func ensureBinding(doc *Document, scope *Scope, name string, kind BindingKind, decl textpos.Range) *Binding {
	for _, binding := range scope.Bindings {
		if binding.Name == name {
			return binding
		}
	}
	return doc.addBinding(scope, name, kind, decl, nil)
}

func (d *Document) addBinding(scope *Scope, name string, kind BindingKind, decl textpos.Range, origin *Binding) *Binding {
	binding := &Binding{Name: name, Kind: kind, Decl: decl, Scope: scope, Origin: origin}
	scope.Bindings = append(scope.Bindings, binding)
	d.Bindings = append(d.Bindings, binding)
	return binding
}

func (d *Document) addStringVariable(active []scopeFrame, v stringVariable) {
	if v.form == stringComputedName {
		markReadsByName(active)
		return
	}
	binding := resolveVariable(active[len(active)-1].scope, v.name)
	if binding == nil {
		if v.name != "$this" {
			d.Unbound = append(d.Unbound, UnboundVariable{Name: v.name, At: v.at})
		}
		return
	}
	binding.References = append(binding.References, v.at)
	if v.form != stringBracedName {
		return
	}
	if d.braced == nil {
		d.braced = map[textpos.Range]bool{}
	}
	d.braced[v.at] = true
}

func containsPos(r textpos.Range, pos textpos.Position) bool {
	if pos.Line < r.Start.Line || pos.Line > r.End.Line {
		return false
	}
	if pos.Line == r.Start.Line && pos.Character < r.Start.Character {
		return false
	}
	if pos.Line == r.End.Line && pos.Character > r.End.Character {
		return false
	}
	return true
}

func dedupeRanges(in []textpos.Range) []textpos.Range {
	type key struct {
		line int
		col  int
		end  int
	}
	seen := make(map[key]bool, len(in))
	var out []textpos.Range
	for _, rng := range in {
		k := key{line: rng.Start.Line, col: rng.Start.Character, end: rng.End.Character}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, rng)
	}
	return out
}

func ScopeNames(doc *Document) []string {
	var names []string
	for _, scope := range doc.Scopes {
		if scope.Name != "" {
			names = append(names, scope.Name)
		}
	}
	return names
}

func BindingNames(doc *Document) []string {
	var names []string
	for _, binding := range doc.Bindings {
		names = append(names, strings.TrimPrefix(binding.Name, "$"))
	}
	return names
}

func scopeContains(outer, inner textpos.Range) bool {
	if comparePos(outer.Start, inner.Start) > 0 {
		return false
	}
	return comparePos(outer.End, inner.End) >= 0
}

func comparePos(a, b textpos.Position) int {
	if a.Line != b.Line {
		if a.Line < b.Line {
			return -1
		}
		return 1
	}
	if a.Character < b.Character {
		return -1
	}
	if a.Character > b.Character {
		return 1
	}
	return 0
}
