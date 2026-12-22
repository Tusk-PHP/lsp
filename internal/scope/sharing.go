package scope

import (
	"slices"

	"github.com/Tusk-PHP/parser/token"
)

// sharesParent reports whether s is an arrow function, the only scope that
// sees the variables around it.
func (s *Scope) sharesParent() bool {
	return s.Kind == ScopeClosure && s.ExprBody
}

// resolveVariable returns the variable that name is in scope s: its own, or
// the one an arrow function gets from the scopes around it. A superglobal is
// one variable in every scope.
func resolveVariable(s *Scope, name string) *Binding {
	for ; s != nil; s = s.Parent {
		for j := len(s.Bindings) - 1; j >= 0; j-- {
			if b := s.Bindings[j]; b.Name == name && b.Kind != BindingImport {
				return b
			}
		}
		if !s.sharesParent() && !IsAutoGlobal(name) {
			return nil
		}
	}
	return nil
}

// functionHeader is where the parts of a function, closure or arrow function
// are: the parentheses of its parameters and of its `use` list (-1 without
// one), and the `{` or `=>` that starts its body (-1 when it has none).
type functionHeader struct {
	name         string
	open, close  int
	uses, useEnd int
	body         int
}

// readFunctionHeader reads the header of the function at the `function` or
// `fn` token start. ok is false when no parameter list follows; close is -1
// when the list isn't closed.
func readFunctionHeader(t *tokens, start int) (h functionHeader, ok bool) {
	h = functionHeader{uses: -1, useEnd: -1, body: -1}
	i := t.next(start + 1)
	// `function &name(…)`, `function &(…)` and `fn &(…)` return by reference.
	if i >= 0 && isAmpersand(t.kind(i)) {
		i = t.next(i + 1)
	}
	// A method may be named with a reserved word (`function use(…)`,
	// `function list(…)`), which the tokenizer reads as a keyword.
	if i >= 0 && t.kind(i).IsSemiReserved() {
		h.name = t.text(i)
		i = t.next(i + 1)
	}
	if i < 0 || t.kind(i) != token.LeftParen {
		return h, false
	}
	h.open, h.close = i, t.matchingClose(i)
	if h.close < 0 {
		return h, true
	}
	i = t.next(h.close + 1)
	if h.name == "" && i >= 0 && t.kind(i) == token.Use {
		if i = t.next(i + 1); i >= 0 && t.kind(i) == token.LeftParen {
			h.uses, h.useEnd = i, t.matchingClose(i)
			if h.useEnd < 0 {
				return h, true
			}
			i = t.next(h.useEnd + 1)
		}
	}
	for ; i >= 0 && !isStatementEnd(t.kind(i)); i = t.next(i + 1) {
		if k := t.kind(i); k == token.LeftBrace || k == token.DoubleArrow {
			h.body = i
			break
		}
	}
	return h, true
}

// eachParameter calls visit with the variable of each parameter between the
// parentheses at open and close.
func eachParameter(t *tokens, open, close int, visit func(i int)) {
	depth := 0
	named := false
	for i := open + 1; i < close; i++ {
		switch k := t.kind(i); {
		case opensBracket(k):
			depth++
		case closesBracket(k):
			depth--
		case k == token.Comma:
			if depth == 0 {
				named = false
			}
		case k == token.Variable:
			if depth == 0 && !named {
				named = true
				visit(i)
			}
		}
	}
}

// eachFreeVariable calls visit with each variable from start to end that code
// there takes from the scope it's in, in order. A function nested in it has
// its own variables: a closure takes those in its `use` list, an arrow
// function those that aren't its parameters, and a class's body none. bound
// are the parameters of the arrow functions the code is nested in.
func eachFreeVariable(t *tokens, start, end int, bound []string, visit func(i int)) {
	classBody := -1
	for i := start; i <= end; i++ {
		switch t.kind(i) {
		case token.Variable:
			if !slices.Contains(bound, t.text(i)) && !isStaticPropertyAccess(t, i) {
				visit(i)
			}
		case token.Class:
			if isClassKeyword(t, i) {
				classBody = classBodyOpen(t, i)
			}
		case token.LeftBrace:
			if i == classBody {
				if i = t.matchingClose(i); i < 0 {
					return
				}
			}
		case token.Function, token.Fn:
			h, ok := readFunctionHeader(t, i)
			if !ok {
				continue
			}
			if h.close < 0 {
				return
			}
			for u := h.uses + 1; u < h.useEnd; u++ {
				if t.kind(u) == token.Variable && !slices.Contains(bound, t.text(u)) {
					visit(u)
				}
			}
			if h.body < 0 {
				return
			}
			if t.kind(h.body) == token.LeftBrace {
				if i = t.matchingClose(h.body); i < 0 {
					return
				}
				continue
			}
			params := slices.Clone(bound)
			eachParameter(t, h.open, h.close, func(p int) { params = append(params, t.text(p)) })
			bodyStart := t.next(h.body + 1)
			i = t.arrowExpressionEnd(bodyStart)
			eachFreeVariable(t, bodyStart, i, params, visit)
		}
	}
}
