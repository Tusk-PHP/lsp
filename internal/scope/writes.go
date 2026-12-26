package scope

import (
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

// rebindRef points at a rebind whose Until is filled in when its block ends.
// Rebinds are kept by value, so it holds an index rather than a pointer.
type rebindRef struct {
	binding *Binding
	index   int
}

func (b *Binding) addRebind(r Rebind) rebindRef {
	b.Rebinds = append(b.Rebinds, r)
	return rebindRef{b, len(b.Rebinds) - 1}
}

func (r rebindRef) get() *Rebind { return &r.binding.Rebinds[r.index] }

// newRebind returns the rebind of the write at token i. `$x ??= …` may keep
// the binding's value, so it's conditional.
func newRebind(t *tokens, i int, foreachVars map[int]int) (r Rebind, ok bool) {
	r.At = t.rng(i).Start
	if body, isForeach := foreachVars[i]; isForeach {
		// A braceless or `foreach (): … endforeach;` body: where it ends isn't
		// tracked, so the value is never taken as certain.
		r.Conditional = body < 0
		return r, true
	}
	if op := assignmentOperator(t, i); op >= 0 && t.kind(op) == token.CoalesceEqual {
		r.Conditional = true
		return r, true
	}
	r.Conditional = isBracelessBody(t, i) || isShortCircuitOperand(t, i)
	r.afterLabel = followsLabel(t, i)
	return r, true
}

// isBracelessBody reports whether the write at token i is the body of a
// control structure without braces, `if ($a) $x = 1;` or `else $x = 2;`, or
// follows a `case`, alternative-syntax or ternary colon, so it may not run.
func isBracelessBody(t *tokens, i int) bool {
	prev := t.prev(i - 1)
	if prev < 0 {
		return false
	}
	switch t.kind(prev) {
	case token.RightParen, token.Colon, token.Else, token.Do:
		return true
	}
	return false
}

// foreachBodyOpen returns the `{` that opens the body of the foreach at token
// start, or -1 when the body has no braces.
func foreachBodyOpen(t *tokens, start int) int {
	open := t.next(start + 1)
	if open < 0 || t.kind(open) != token.LeftParen {
		return -1
	}
	close := t.matchingClose(open)
	if close < 0 {
		return -1
	}
	body := t.next(close + 1)
	if body < 0 || t.kind(body) != token.LeftBrace {
		return -1
	}
	return body
}

// isCompoundAssignment reports whether the variable at token i is assigned
// by `+=`, `.=` or the like, which reads it first.
func isCompoundAssignment(t *tokens, i int) bool {
	op := t.next(i + 1)
	return op >= 0 && t.kind(op) != token.Equals && t.kind(op) != token.CoalesceEqual && t.kind(op).IsAssignment()
}

func assignmentOperator(t *tokens, i int) int {
	next := t.next(i + 1)
	if next < 0 {
		return -1
	}
	if k := t.kind(next); k == token.Equals || k == token.CoalesceEqual {
		return next
	}
	return -1
}

func isSubscriptWrite(t *tokens, i int) bool {
	next := t.next(i + 1)
	if next < 0 || t.kind(next) != token.LeftBracket {
		return false
	}
	for next >= 0 && t.kind(next) == token.LeftBracket {
		end := t.matchingClose(next)
		if end < 0 {
			return false
		}
		next = t.next(end + 1)
	}
	return next >= 0 && t.kind(next) == token.Equals
}

// isOutArgument reports whether the variable at i is a whole argument of a call
// that may write to it.
func isOutArgument(t *tokens, i int, outArg func(OutArgument) bool) bool {
	if outArg == nil {
		return false
	}
	prev, next := t.prev(i-1), t.next(i+1)
	if prev < 0 || next < 0 {
		return false
	}
	if t.kind(prev) != token.LeftParen && t.kind(prev) != token.Comma {
		return false
	}
	if t.kind(next) != token.RightParen && t.kind(next) != token.Comma {
		return false
	}

	arg, depth := 0, 0
	open := prev
	for ; open >= 0; open = t.prev(open - 1) {
		kind := t.kind(open)
		if depth == 0 && kind == token.LeftParen {
			break
		}
		switch {
		case closesBracket(kind):
			depth++
		case opensBracket(kind):
			if depth == 0 {
				return false
			}
			depth--
		case kind == token.Comma:
			if depth == 0 {
				arg++
			}
		case isStatementEnd(kind):
			if depth == 0 {
				return false
			}
		}
	}
	if open < 0 {
		return false
	}

	callee := t.prev(open - 1)
	if callee < 0 {
		return false
	}
	start := t.rng(open).Start
	unnamed := OutArgument{Line: start.Line, Column: start.Character, Index: arg}
	switch k := t.kind(callee); {
	case k == token.Variable, k == token.RightParen, k == token.RightBracket:
		return outArg(unnamed)
	case k == token.Static:
		before := t.prev(callee - 1)
		return before >= 0 && t.kind(before) == token.New && outArg(unnamed)
	case !isName(k):
		return false
	}
	if before := t.prev(callee - 1); before >= 0 {
		switch k := t.kind(before); {
		case isMemberAccess(k), k == token.DoubleColon, k == token.New:
			return outArg(unnamed)
		case k == token.Function:
			return false
		}
	}
	name := t.rng(callee).Start
	return outArg(OutArgument{Callee: t.text(callee), Line: name.Line, Column: name.Character, Index: arg})
}

func buildAssignment(t *tokens, variableIdx, equalsIdx, relativeBraceDepth int) *Assignment {
	stmtStart := lexer.StatementStart(t.list, variableIdx)
	stmtEnd := findStatementEnd(t, equalsIdx+1)
	exprStart := t.next(equalsIdx + 1)
	if stmtEnd < 0 || exprStart < 0 {
		return nil
	}

	exprEnd := t.prev(stmtEnd - 1)
	if exprEnd < exprStart {
		return nil
	}

	stmtLast := stmtEnd
	if t.kind(stmtEnd) != token.Semicolon {
		stmtLast = exprEnd
	}
	return &Assignment{
		Variable:           t.rng(variableIdx),
		Expression:         textpos.Range{Start: t.rng(exprStart).Start, End: t.rng(exprEnd).End},
		Statement:          textpos.Range{Start: t.rng(stmtStart).Start, End: t.rng(stmtLast).End},
		RelativeBraceDepth: relativeBraceDepth,
		DirectStatement:    stmtStart == variableIdx && isStatementEnd(t.kind(stmtEnd)) && !followsEchoTag(t, stmtStart),
	}
}

func followsEchoTag(t *tokens, stmtStart int) bool {
	prev := t.prev(stmtStart - 1)
	return prev >= 0 && t.kind(prev) == token.OpenTagWithEcho
}

func findStatementEnd(t *tokens, start int) int {
	depthParen := 0
	depthBracket := 0
	depthBrace := 0
	for i := start; i < len(t.list); i++ {
		switch k := t.kind(i); {
		case k == token.LeftParen:
			depthParen++
		case k == token.RightParen:
			if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				return -1
			}
			if depthParen > 0 {
				depthParen--
			}
		case opensSquare(k):
			depthBracket++
		case k == token.RightBracket:
			if depthBracket == 0 && depthParen == 0 && depthBrace == 0 {
				return -1
			}
			if depthBracket > 0 {
				depthBracket--
			}
		case k == token.LeftBrace:
			depthBrace++
		case k == token.RightBrace:
			if depthBrace == 0 && depthParen == 0 && depthBracket == 0 {
				return -1
			}
			if depthBrace > 0 {
				depthBrace--
			}
		case isStatementEnd(k):
			if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				return i
			}
		}
	}
	return -1
}
