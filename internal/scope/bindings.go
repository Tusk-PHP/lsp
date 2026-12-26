package scope

import (
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

func parseFunctionLike(t *tokens, start int, parent *Scope, doc *Document, named ScopeKind) (*pendingScope, map[int]*Binding) {
	h, ok := readFunctionHeader(t, start)
	if !ok {
		return nil, nil
	}
	kind := ScopeClosure
	if h.name != "" {
		kind = named
	}

	scope := &Scope{Kind: kind, Name: h.name, Parent: parent, Range: textpos.Range{Start: t.rng(start).Start}}
	doc.Scopes = append(doc.Scopes, scope)
	decls := map[int]*Binding{}

	if h.close < 0 {
		return nil, decls
	}
	bindParameters(t, h.open, h.close, scope, doc, decls)

	for i := h.uses + 1; i < h.useEnd; i++ {
		if t.kind(i) != token.Variable {
			continue
		}
		origin := resolveVariable(parent, t.text(i))
		if prev := t.prev(i - 1); origin == nil && prev > h.uses && isAmpersand(t.kind(prev)) {
			origin = doc.addBinding(parent, t.text(i), BindingImplicit, t.rng(i), nil)
		}
		decls[i] = doc.addBinding(scope, t.text(i), BindingClosureUse, t.rng(i), origin)
	}

	if h.body >= 0 && t.kind(h.body) == token.LeftBrace {
		return &pendingScope{scope: scope, bodyOpenIndex: h.body}, decls
	}
	if h.body >= 0 {
		bodyStart := t.next(h.body + 1)
		bodyEnd := t.arrowExpressionEnd(bodyStart)
		if bodyEnd < 0 {
			scope.Range.End = scope.Range.Start
			return nil, decls
		}
		scope.ExprBody = true
		scope.Range.End = t.rng(bodyEnd).End
		bindArrowCaptures(t, bodyStart, bodyEnd, scope, doc, decls)
		return &pendingScope{
			scope:          scope,
			bodyOpenIndex:  bodyStart,
			bodyCloseIndex: bodyEnd,
			expressionBody: true,
		}, decls
	}
	// An interface's or abstract method is its header alone.
	scope.Range.End = t.rng(h.close).End
	return nil, decls
}

func bindParameters(t *tokens, open, close int, scope *Scope, doc *Document, decls map[int]*Binding) {
	eachParameter(t, open, close, func(i int) {
		decls[i] = doc.addBinding(scope, t.text(i), BindingParameter, t.rng(i), nil)
	})
}

func parseForeachBindings(t *tokens, start int, scope *Scope, doc *Document) map[int]*Binding {
	decls := map[int]*Binding{}
	open := t.next(start + 1)
	if open < 0 || t.kind(open) != token.LeftParen {
		return decls
	}
	close := t.matchingClose(open)
	if close < 0 {
		return decls
	}

	depth := 1
	afterAs := false
	seenArrow := false
	var headerVars []int
	for i := open + 1; i < close; i++ {
		switch t.kind(i) {
		case token.LeftParen, token.LeftBracket, token.Attribute:
			depth++
		case token.RightParen, token.RightBracket:
			depth--
		case token.As:
			if depth == 1 {
				afterAs = true
			}
		case token.DoubleArrow:
			if afterAs && depth == 1 {
				seenArrow = true
			}
		case token.Variable:
			if !afterAs {
				continue
			}
			if depth == 1 {
				headerVars = append(headerVars, i)
				continue
			}
			decls[i] = ensureBinding(doc, scope, t.text(i), BindingDestructure, t.rng(i))
		}
	}
	for idx, tokIdx := range headerVars {
		kind := BindingForeachValue
		if seenArrow && idx == 0 {
			kind = BindingForeachKey
		}
		decls[tokIdx] = ensureBinding(doc, scope, t.text(tokIdx), kind, t.rng(tokIdx))
	}
	return decls
}

func parseCatchBindings(t *tokens, start int, scope *Scope, doc *Document) map[int]*Binding {
	decls := map[int]*Binding{}
	open := t.next(start + 1)
	if open < 0 || t.kind(open) != token.LeftParen {
		return decls
	}
	close := t.matchingClose(open)
	if close < 0 {
		return decls
	}
	for i := open + 1; i < close; i++ {
		if t.kind(i) == token.Variable {
			decls[i] = ensureBinding(doc, scope, t.text(i), BindingCatch, t.rng(i))
		}
	}
	return decls
}

// catchTypes returns the class names in `catch (A|\B\C $e)`, as written,
// for the catch at token start whose variable is token v.
func catchTypes(t *tokens, start, v int) []string {
	open := t.next(start + 1)
	var names []string
	for i := open + 1; i < v; i++ {
		switch k := t.kind(i); {
		case isName(k):
			names = append(names, t.text(i))
		case k == token.BitwiseOr:
		default:
			return nil
		}
	}
	return names
}

// catchBodyOpen returns the `{` that opens the body of the catch at token
// start, or -1.
func catchBodyOpen(t *tokens, start int) int {
	open := t.next(start + 1)
	if open < 0 || t.kind(open) != token.LeftParen {
		return -1
	}
	close := t.matchingClose(open)
	if close < 0 {
		return -1
	}
	if body := t.next(close + 1); body >= 0 && t.kind(body) == token.LeftBrace {
		return body
	}
	return -1
}

func parseDestructureBindings(t *tokens, start int, scope *Scope, doc *Document) map[int]*Binding {
	decls := map[int]*Binding{}
	prev := t.prev(start - 1)
	if prev >= 0 {
		switch k := t.kind(prev); {
		case k == token.Equals, k == token.DoubleArrow, isMemberAccess(k), k == token.DoubleColon:
			return decls
		// A subscript, as in `$a[$key] = 1`, rather than a destructuring.
		case k == token.Variable, isName(k), k == token.RightBracket, k == token.RightParen:
			return decls
		}
	}
	close := t.matchingClose(start)
	if close < 0 {
		return decls
	}
	next := t.next(close + 1)
	if next < 0 || t.kind(next) != token.Equals {
		return decls
	}
	for i := start + 1; i < close; i++ {
		if t.kind(i) == token.Variable {
			decls[i] = ensureBinding(doc, scope, t.text(i), BindingDestructure, t.rng(i))
		}
	}
	return decls
}

func parseListDestructureBindings(t *tokens, start int, scope *Scope, doc *Document) map[int]*Binding {
	decls := map[int]*Binding{}
	open := t.next(start + 1)
	if open < 0 || t.kind(open) != token.LeftParen {
		return decls
	}
	close := t.matchingClose(open)
	if close < 0 {
		return decls
	}
	next := t.next(close + 1)
	if next < 0 || t.kind(next) != token.Equals {
		return decls
	}
	for i := open + 1; i < close; i++ {
		if t.kind(i) == token.Variable {
			decls[i] = ensureBinding(doc, scope, t.text(i), BindingDestructure, t.rng(i))
		}
	}
	return decls
}

// parseGlobalOrStaticBindings declares the variables of `global $a, $b;` and
// `static $a, $b = 1;`. Those with an initializer are left to the assignment path.
func parseGlobalOrStaticBindings(t *tokens, start int, scope *Scope, doc *Document, statics map[int]bool) map[int]*Binding {
	decls := map[int]*Binding{}
	i := t.next(start + 1)
	for i >= 0 && t.kind(i) == token.Variable {
		if t.kind(start) == token.Static {
			statics[i] = true
		}
		next := t.next(i + 1)
		if next < 0 {
			break
		}
		if t.kind(next) != token.Equals {
			decls[i] = ensureBinding(doc, scope, t.text(i), BindingVariable, t.rng(i))
		}
		depth := 0
		for next < len(t.list) && (depth > 0 || (t.kind(next) != token.Comma && !isStatementEnd(t.kind(next)))) {
			switch t.kind(next) {
			case token.LeftParen, token.LeftBracket, token.Attribute:
				depth++
			case token.RightParen, token.RightBracket:
				depth--
			}
			next++
		}
		if next >= len(t.list) || isStatementEnd(t.kind(next)) {
			break
		}
		i = t.next(next + 1)
	}
	return decls
}

// inPropertyHookBlock reports whether this is directly inside the braces after
// a property's name: one level into a class body, and not in a function.
func inPropertyHookBlock(bodies []classBody, braceDepth, activeLen int) bool {
	if len(bodies) == 0 {
		return false
	}
	body := bodies[len(bodies)-1]
	return body.braceDepth+1 == braceDepth && body.activeLen == activeLen
}

func isPropertyHook(t *tokens, i int) bool {
	if t.kind(i) != token.Identifier || (!token.EqualFold(t.text(i), "get") && !token.EqualFold(t.text(i), "set")) {
		return false
	}
	next := t.next(i + 1)
	if next < 0 {
		return false
	}
	switch t.kind(next) {
	case token.LeftBrace, token.DoubleArrow, token.LeftParen:
		return true
	}
	return false
}

// parsePropertyHook gives a PHP 8.4 `get` or `set` hook its own scope. A `set`
// hook has its parameter, which is an implicit $value unless it names its own.
func parsePropertyHook(t *tokens, start int, parent *Scope, doc *Document) (*pendingScope, map[int]*Binding) {
	scope := &Scope{Kind: ScopeMethod, Name: t.text(start), Parent: parent, Range: textpos.Range{Start: t.rng(start).Start}}
	doc.Scopes = append(doc.Scopes, scope)
	decls := map[int]*Binding{}

	j := t.next(start + 1)
	if j >= 0 && t.kind(j) == token.LeftParen {
		closeParen := t.matchingClose(j)
		if closeParen < 0 {
			return nil, nil
		}
		bindParameters(t, j, closeParen, scope, doc, decls)
		j = t.next(closeParen + 1)
	} else if token.EqualFold(t.text(start), "set") {
		doc.addBinding(scope, "$value", BindingParameter, t.rng(start), nil).Implicit = true
	}
	if j < 0 {
		return nil, nil
	}
	switch t.kind(j) {
	case token.LeftBrace:
		return &pendingScope{scope: scope, bodyOpenIndex: j}, decls
	case token.DoubleArrow:
		bodyStart := t.next(j + 1)
		bodyEnd := t.arrowExpressionEnd(bodyStart)
		if bodyEnd < 0 {
			return nil, nil
		}
		scope.ExprBody = true
		scope.Range.End = t.rng(bodyEnd).End
		return &pendingScope{scope: scope, bodyOpenIndex: bodyStart, bodyCloseIndex: bodyEnd, expressionBody: true}, decls
	}
	return nil, nil
}

func parseUseBindings(t *tokens, doc *Document, scope *Scope) map[int]*Binding {
	decls := map[int]*Binding{}
	braceDepth := 0
	for i := 0; i < len(t.list); i++ {
		switch t.kind(i) {
		case token.LeftBrace:
			braceDepth++
		case token.RightBrace:
			if braceDepth > 0 {
				braceDepth--
			}
		case token.Use:
			if braceDepth != 0 {
				continue
			}
			for idx, binding := range parseSingleUseBinding(t, i, doc, scope) {
				decls[idx] = binding
			}
		}
	}
	return decls
}

func parseSingleUseBinding(t *tokens, start int, doc *Document, scope *Scope) map[int]*Binding {
	decls := map[int]*Binding{}
	semi := statementEnd(t, start+1)
	if semi < 0 {
		return decls
	}
	openGroup := -1
	for i := start + 1; i < semi; i++ {
		if t.kind(i) == token.LeftBrace {
			openGroup = i
			break
		}
	}
	if openGroup < 0 {
		if idx := useAliasTokenIndex(t, start+1, semi); idx >= 0 {
			decls[idx] = addImport(t, doc, scope, idx)
		}
		return decls
	}
	closeGroup := t.matchingClose(openGroup)
	if closeGroup < 0 || closeGroup > semi {
		return decls
	}
	itemStart := openGroup + 1
	for i := openGroup + 1; i <= closeGroup; i++ {
		if i < closeGroup && t.kind(i) != token.Comma {
			continue
		}
		if idx := useAliasTokenIndex(t, itemStart, i); idx >= 0 {
			decls[idx] = addImport(t, doc, scope, idx)
		}
		itemStart = i + 1
	}
	return decls
}

func addImport(t *tokens, doc *Document, scope *Scope, idx int) *Binding {
	name, at := t.lastSegment(idx)
	return doc.addBinding(scope, name, BindingImport, at, nil)
}

func useAliasTokenIndex(t *tokens, start, end int) int {
	last := -1
	for i := start; i < end; i++ {
		switch k := t.kind(i); {
		case k == token.As:
			alias := t.next(i + 1)
			if alias >= end || t.kind(alias) != token.Identifier {
				return -1
			}
			return alias
		case isName(k):
			last = i
		}
	}
	return last
}

// bindArrowCaptures binds the variables the arrow function scope takes from
// the scopes around it, for itself or for a function nested in it.
func bindArrowCaptures(t *tokens, bodyStart, bodyEnd int, scope *Scope, doc *Document, decls map[int]*Binding) {
	eachFreeVariable(t, bodyStart, bodyEnd, nil, func(i int) {
		if binding := resolveVariable(scope, t.text(i)); binding != nil && binding.Scope != scope {
			decls[i] = ensureArrowCapture(doc, scope, binding, t.rng(i))
		}
	})
}

func ensureArrowCapture(doc *Document, scope *Scope, origin *Binding, ref textpos.Range) *Binding {
	for _, binding := range scope.Bindings {
		if binding.Name == origin.Name && binding.Kind == BindingClosureUse && binding.Origin == origin {
			binding.References = append(binding.References, ref)
			return binding
		}
	}
	return doc.addBinding(scope, origin.Name, BindingClosureUse, ref, origin)
}
