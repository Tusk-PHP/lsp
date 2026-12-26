package scope

import (
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

type Collector struct {
	// OutArg, if set, reports whether a call may write to an argument: the
	// Index'th (0-based) of the call written at Line and Column. Callee is the
	// function's name as written, or "" when it can't be told from the source
	// alone, such as for methods.
	OutArg func(OutArgument) bool
}

type OutArgument struct {
	Callee       string
	Line, Column int
	Index        int
}

func NewCollector() *Collector {
	return &Collector{}
}

func Collect(source string) *Document {
	return NewCollector().Collect(source)
}

func (c *Collector) Collect(source string) *Document {
	return c.collect(lexTokens(source))
}

type scopeFrame struct {
	scope      *Scope
	braceDepth int
	exprEnd    int
}

type pendingScope struct {
	scope          *Scope
	bodyOpenIndex  int
	bodyCloseIndex int
	expressionBody bool
}

func (c *Collector) collect(t *tokens) *Document {
	doc := &Document{}
	root := &Scope{Kind: ScopeFile, Range: textpos.Range{End: t.fileEnd()}}
	doc.root = root
	doc.Scopes = append(doc.Scopes, root)

	active := []scopeFrame{{scope: root, braceDepth: 0, exprEnd: -1}}
	var pending []pendingScope
	declByToken := map[int]*Binding{}
	braceDepth := 0
	var classBodies []classBody
	pendingClassBody := -1
	// Rebinds wait for the end of the block they're in: blocks has one entry
	// per open brace, rootRebinds those outside any.
	var blocks [][]rebindRef
	var rootRebinds []rebindRef
	foreachVars := map[int]int{}   // foreach variable token → its loop body's `{`, or -1
	caught := map[int][]string{}   // catch variable token → the classes it catches, as written
	statics := map[int]bool{}      // variable tokens a `static` statement declares
	destructured := map[int]bool{} // variable tokens written by `[…] = …` or `list(…) = …`
	catchBodies := map[int]int{}   // catch variable token → its catch body's `{`
	// loop or catch body `{` → the rebinds of its foreach or catch variables,
	// which hold only to the end of that body.
	foreachBodies := map[int][]rebindRef{}
	flow := newFlowState(doc, t)
	// inBlock has a rebind hold to the end of the innermost open block.
	inBlock := func(r rebindRef) {
		if len(blocks) == 0 {
			rootRebinds = append(rootRebinds, r)
			return
		}
		blocks[len(blocks)-1] = append(blocks[len(blocks)-1], r)
	}

	popFinishedExpressions := func(i int) {
		for len(active) > 1 && active[len(active)-1].exprEnd == i {
			active[len(active)-1].scope.Range.End = t.rng(i).End
			active = active[:len(active)-1]
		}
	}

	for idx, binding := range parseUseBindings(t, doc, root) {
		declByToken[idx] = binding
	}

	nextString := 0
	for i := 0; i < len(t.list); i++ {
		kind := t.kind(i)

		for len(pending) > 0 && pending[len(pending)-1].bodyOpenIndex == i && pending[len(pending)-1].expressionBody {
			body := pending[len(pending)-1]
			active = append(active, scopeFrame{scope: body.scope, braceDepth: braceDepth, exprEnd: body.bodyCloseIndex})
			pending = pending[:len(pending)-1]
		}

		if isClassKeyword(t, i) {
			pendingClassBody = classBodyOpen(t, i)
		}

		inClassBody := len(classBodies) > 0 && classBodies[len(classBodies)-1].braceDepth == braceDepth && classBodies[len(classBodies)-1].activeLen == len(active)

		if !inClassBody && (kind == token.Static || kind == token.Global) {
			for idx, binding := range parseGlobalOrStaticBindings(t, i, active[len(active)-1].scope, doc, statics) {
				declByToken[idx] = binding
			}
		}

		if kind == token.Function || kind == token.Fn {
			named := ScopeFunction
			if inClassBody {
				named = ScopeMethod
			}
			if ps, decls := parseFunctionLike(t, i, active[len(active)-1].scope, doc, named); ps != nil {
				pending = append(pending, *ps)
				for idx, binding := range decls {
					declByToken[idx] = binding
				}
			}
		}

		if kind == token.Foreach {
			body := foreachBodyOpen(t, i)
			for idx, binding := range parseForeachBindings(t, i, active[len(active)-1].scope, doc) {
				declByToken[idx] = binding
				foreachVars[idx] = body
			}
		}

		if kind == token.Catch {
			for idx, binding := range parseCatchBindings(t, i, active[len(active)-1].scope, doc) {
				declByToken[idx] = binding
				caught[idx] = catchTypes(t, i, idx)
				if body := catchBodyOpen(t, i); body >= 0 {
					catchBodies[idx] = body
				}
			}
		}

		if kind == token.List {
			for idx, binding := range parseListDestructureBindings(t, i, active[len(active)-1].scope, doc) {
				declByToken[idx] = binding
				destructured[idx] = true
			}
		}

		if kind == token.LeftBracket {
			for idx, binding := range parseDestructureBindings(t, i, active[len(active)-1].scope, doc) {
				declByToken[idx] = binding
				destructured[idx] = true
			}
		}

		if kind == token.Variable {
			if _, isDecl := declByToken[i]; !isDecl && (inClassBody || isStaticPropertyAccess(t, i)) {
				doc.Properties = append(doc.Properties, t.rng(i))
				popFinishedExpressions(i)
				continue
			}
		}

		if kind == token.Variable {
			_, isDecl := declByToken[i]
			if next := assignmentOperator(t, i); !isDecl && next >= 0 && !isDynamicMemberName(t, i) {
				current := active[len(active)-1]
				binding := ensureBinding(doc, current.scope, t.text(i), BindingVariable, t.rng(i))
				declByToken[i] = binding
				if assignment := buildAssignment(t, i, next, braceDepth-current.braceDepth); assignment != nil {
					binding.Assignments = append(binding.Assignments, assignment)
				}
			}
		}

		if inPropertyHookBlock(classBodies, braceDepth, len(active)) && isPropertyHook(t, i) {
			if ps, decls := parsePropertyHook(t, i, active[len(active)-1].scope, doc); ps != nil {
				pending = append(pending, *ps)
				for idx, binding := range decls {
					declByToken[idx] = binding
				}
			}
		}

		flow.keyword(t, i)

		if readsVariablesByName(t, i) {
			markReadsByName(active)
		}

		if kind == token.LeftBrace {
			braceDepth++
			idx := flow.openBlock(t, i)
			for _, r := range foreachBodies[i] {
				r.get().block = idx
			}
			blocks = append(blocks, foreachBodies[i])
			delete(foreachBodies, i)
			for len(pending) > 0 && pending[len(pending)-1].bodyOpenIndex == i && !pending[len(pending)-1].expressionBody {
				active = append(active, scopeFrame{scope: pending[len(pending)-1].scope, braceDepth: braceDepth, exprEnd: -1})
				pending = pending[:len(pending)-1]
			}
			if i == pendingClassBody {
				classBodies = append(classBodies, classBody{braceDepth: braceDepth, activeLen: len(active)})
			}
			continue
		}

		for ; nextString < len(t.strings) && t.strings[nextString].literal == i; nextString++ {
			doc.addStringVariable(active, t.strings[nextString])
		}

		if kind == token.Variable {
			if binding, ok := declByToken[i]; ok {
				_, isForeach := foreachVars[i]
				if binding.Decl == t.rng(i) {
					binding.declEffect = writeEffect(t, i, isForeach)
					binding.declEffect.destructure = destructured[i]
					binding.declCaught = caught[i]
					binding.Static = statics[i]
				} else {
					binding.Writes = append(binding.Writes, t.rng(i))
					if r, ok := newRebind(t, i, foreachVars); ok {
						r.block = flow.current()
						r.effect = writeEffect(t, i, isForeach)
						r.effect.destructure = destructured[i]
						r.Caught = caught[i]
						r.alternative = flow.alternative > 0
						r := binding.addRebind(r)
						if body, ok := foreachVars[i]; ok && body >= 0 {
							foreachBodies[body] = append(foreachBodies[body], r)
						} else if body, ok := catchBodies[i]; ok {
							foreachBodies[body] = append(foreachBodies[body], r)
						} else {
							inBlock(r)
						}
					}
				}
			} else if binding := resolveVariable(active[len(active)-1].scope, t.text(i)); binding != nil {
				binding.References = append(binding.References, t.rng(i))
				if isCompoundAssignment(t, i) && !isDynamicMemberName(t, i) {
					inBlock(binding.addRebind(Rebind{
						At:          t.rng(i).Start,
						Compound:    true,
						Conditional: isBracelessBody(t, i) || isShortCircuitOperand(t, i),
						afterLabel:  followsLabel(t, i),
						block:       flow.current(),
						effect:      writeEffect(t, i, false),
						alternative: flow.alternative > 0,
					}))
				}
			} else if isSubscriptWrite(t, i) || isOutArgument(t, i, c.OutArg) {
				doc.addBinding(active[len(active)-1].scope, t.text(i), BindingImplicit, t.rng(i), nil)
			} else if t.text(i) != "$this" {
				doc.Unbound = append(doc.Unbound, UnboundVariable{Name: t.text(i), At: t.rng(i)})
			}
			popFinishedExpressions(i)
			continue
		}

		if kind == token.RightBrace {
			if len(blocks) > 0 {
				for _, r := range blocks[len(blocks)-1] {
					r.get().Until = t.rng(i).Start
				}
				blocks = blocks[:len(blocks)-1]
			}
			flow.closeBlock(t, i)
			for len(active) > 1 && active[len(active)-1].braceDepth == braceDepth {
				active[len(active)-1].scope.Range.End = t.rng(i).End
				active = active[:len(active)-1]
			}
			if len(classBodies) > 0 && classBodies[len(classBodies)-1].braceDepth == braceDepth {
				classBodies = classBodies[:len(classBodies)-1]
			}
			if braceDepth > 0 {
				braceDepth--
			}
		}

		popFinishedExpressions(i)
	}

	// Blocks left open run to the end of the file.
	flow.closeAll(root.Range.End)
	for _, block := range append(blocks, rootRebinds) {
		for _, r := range block {
			r.get().Until = root.Range.End
		}
	}
	for _, rs := range foreachBodies {
		for _, r := range rs {
			r.get().Until = root.Range.End
		}
	}

	for _, frame := range active[1:] {
		if frame.exprEnd < 0 {
			frame.scope.Range.End = root.Range.End
		}
	}
	for _, ps := range pending {
		if ps.scope.Range.End == (textpos.Position{}) {
			ps.scope.Range.End = root.Range.End
		}
	}

	return doc
}

// classBody is a class-like's open body. A variable directly inside one, with no
// function opened since, is a property.
type classBody struct {
	braceDepth int
	activeLen  int
}

func isClassKeyword(t *tokens, i int) bool {
	switch t.kind(i) {
	case token.Class, token.Interface, token.Trait, token.Enum:
	default:
		return false
	}
	if prev := t.prev(i - 1); prev >= 0 {
		switch t.kind(prev) {
		case token.DoubleColon, token.Function:
			return false
		}
	}
	return true
}

// classBodyOpen returns the index of the brace opening the body of the class-like
// declared at start, or -1 if it's not a declaration. Only an anonymous class can
// have an argument list.
func classBodyOpen(t *tokens, start int) int {
	for i := t.next(start + 1); i >= 0 && i < len(t.list); i = t.next(i + 1) {
		switch t.kind(i) {
		case token.LeftBrace:
			return i
		case token.LeftParen:
			if t.kind(start) != token.Class {
				return -1
			}
			if i = t.matchingClose(i); i < 0 {
				return -1
			}
		case token.Semicolon, token.CloseTag, token.RightBrace, token.RightParen, token.Equals:
			return -1
		}
	}
	return -1
}

// isStaticPropertyAccess matches `self::$name`, but not `self::$name()`, which
// calls the method named by the variable, unless it names the class to
// instantiate: in `new static::$builder($q)` the parentheses hold the
// constructor's arguments.
func isStaticPropertyAccess(t *tokens, i int) bool {
	prev := t.prev(i - 1)
	if prev < 0 || t.kind(prev) != token.DoubleColon {
		return false
	}
	next := t.next(i + 1)
	return next < 0 || t.kind(next) != token.LeftParen || isNewClassReference(t, prev)
}

// isNewClassReference reports whether the `::` at i belongs to the class
// reference of a `new`, as in `new static::$a::$b()`, `new \Foo::$cls()`,
// `new $this->map[$k]::$cls()` or `new ($factory)::$cls()`. A call earlier in the
// chain ends the class reference, so `new Foo()::$m()` isn't one.
func isNewClassReference(t *tokens, i int) bool {
	j := t.prev(i - 1)
	for j >= 0 {
		switch k := t.kind(j); {
		case k == token.RightBracket:
			open := t.matchingOpen(j)
			if open < 0 {
				return false
			}
			j = t.prev(open - 1)
			continue
		case k == token.RightParen:
			open := t.matchingOpen(j)
			before := t.prev(open - 1)
			return open >= 0 && before >= 0 && t.kind(before) == token.New
		case k == token.Variable, k == token.Static, isName(k):
		default:
			return false
		}
		prev := t.prev(j - 1)
		if prev < 0 {
			return false
		}
		switch k := t.kind(prev); {
		case k == token.New:
			return true
		case k == token.DoubleColon, isMemberAccess(k):
			j = t.prev(prev - 1)
		default:
			return false
		}
	}
	return false
}

// followsLabel reports whether the statement at token i comes right after a
// `case …:` or `default:`.
func followsLabel(t *tokens, i int) bool {
	colon := t.prev(i - 1)
	return colon >= 0 && t.kind(colon) == token.Colon && endsLabel(t, colon)
}

func statementEnd(t *tokens, start int) int {
	for i := start; i < len(t.list); i++ {
		if isStatementEnd(t.kind(i)) {
			return i
		}
	}
	return -1
}
