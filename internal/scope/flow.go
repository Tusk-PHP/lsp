package scope

import (
	"sort"

	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// The collector records enough of a file's control flow to tell which writes
// to a variable can reach a read: the braced blocks and what opens them, the
// jumps out of them (break, continue, goto) and the case labels that enter a
// switch part-way. It's not flow analysis: where the shape is one this can't
// follow, a write is taken to reach rather than not, so a variable's type gets
// wider, never wrong.

type blockKind uint8

const (
	blockOther blockKind = iota
	blockIf
	blockElseIf
	blockElse
	blockLoop
	blockSwitch
	blockTry
	blockFinally
)

// block is a pair of braces.
type block struct {
	open, close textpos.Position // the `{` and the `}`
	// head is a loop's or switch's `(`, where a foreach writes its variables
	// again at the start of each turn; the `{` when there's none.
	head   textpos.Position
	parent int // the block around it, or -1
	kind   blockKind
	// prev and next link the blocks of one if/elseif/else chain, or -1.
	prev, next int
	// hasDefault is set for a switch with a `default`, and mixed for one whose
	// labels include those of a `switch (…): … endswitch;` inside it.
	hasDefault, mixed bool
	// loose is set when the block may be the body of a loop without braces,
	// as in `foreach (…) if (…) { … }`, which a `break` in it leaves.
	loose bool
}

// flowMark is a jump, with the loop or switch it leaves (-1 when that isn't
// known).
type flowMark struct {
	at    textpos.Position
	block int
}

// exitMark is a statement directly in a block that always leaves it, not one
// under a condition of its own: `return`, `throw`, `exit`, `break` or
// `continue`.
type exitMark struct {
	at    textpos.Position
	block int
	// target is the loop or switch a `break` or `continue` leaves, or
	// leavesFunction.
	target int
	// again is set for a `continue`, which goes on to a loop's next turn.
	again bool
}

const leavesFunction = -1

// flowState follows the open blocks while the collector walks the tokens.
type flowState struct {
	doc  *Document
	open []int       // indexes into doc.blocks of the blocks still open
	ifs  map[int]int // `}` token of an if or elseif block → the block
	// alternative counts the open `if (…):`, `foreach (…):` and the like.
	alternative int
}

func newFlowState(doc *Document, t *tokens) *flowState {
	n := 0
	for i := range t.list {
		if t.kind(i) == token.LeftBrace {
			n++
		}
	}
	doc.blocks = make([]block, 0, n)
	return &flowState{doc: doc, ifs: map[int]int{}}
}

// current is the innermost open block, or -1.
func (f *flowState) current() int {
	if len(f.open) == 0 {
		return -1
	}
	return f.open[len(f.open)-1]
}

// openBlock records the block opened by the `{` at token i and returns it.
func (f *flowState) openBlock(t *tokens, i int) int {
	b := block{open: t.rng(i).Start, parent: f.current(), prev: -1, next: -1}
	b.kind, b.prev, b.loose = f.blockOpener(t, i)
	b.head = b.open
	if b.kind == blockLoop || b.kind == blockSwitch {
		if c := t.prev(i - 1); c >= 0 && t.kind(c) == token.RightParen {
			if o := t.matchingOpen(c); o >= 0 {
				b.head = t.rng(o).Start
			}
		}
	}
	idx := len(f.doc.blocks)
	if b.prev >= 0 {
		f.doc.blocks[b.prev].next = idx
	}
	f.doc.blocks = append(f.doc.blocks, b)
	f.open = append(f.open, idx)
	return idx
}

// closeBlock ends the innermost block at the `}` at token i.
func (f *flowState) closeBlock(t *tokens, i int) {
	idx := f.current()
	if idx < 0 {
		return
	}
	f.open = f.open[:len(f.open)-1]
	b := &f.doc.blocks[idx]
	b.close = t.rng(i).Start
	if b.kind == blockIf || b.kind == blockElseIf {
		f.ifs[i] = idx
	}
}

// closeAll ends the blocks left open at end.
func (f *flowState) closeAll(end textpos.Position) {
	for _, idx := range f.open {
		f.doc.blocks[idx].close = end
	}
	f.open = nil
}

// keyword records a jump, a case label or the bounds of an alternative-syntax
// block at token i.
func (f *flowState) keyword(t *tokens, i int) {
	switch t.kind(i) {
	case token.Break, token.Continue:
		target := -1
		// `break 2` leaves more than the innermost loop or switch.
		if n := t.next(i + 1); n < 0 || (t.kind(n) != token.IntegerLiteral && t.kind(n) != token.FloatLiteral) {
			target = f.innermost(blockLoop, blockSwitch)
		}
		f.doc.jumps = append(f.doc.jumps, flowMark{at: t.rng(i).Start, block: target})
		if target >= 0 {
			f.exit(t, i, target)
		}
	case token.Goto:
		f.doc.jumps = append(f.doc.jumps, flowMark{at: t.rng(i).Start, block: -1})
	case token.Return, token.Throw, token.Exit:
		f.exit(t, i, leavesFunction)
	case token.Colon:
		if opensAlternative(t, i) {
			f.alternative++
		}
	case token.EndIf, token.EndFor, token.EndForeach, token.EndWhile, token.EndSwitch:
		f.alternative = max(0, f.alternative-1)
	case token.Case, token.Default:
		if idx := f.current(); idx >= 0 {
			b := &f.doc.blocks[idx]
			b.hasDefault = b.hasDefault || t.kind(i) == token.Default
			b.mixed = b.mixed || f.alternative > 0
			if f.doc.labels == nil {
				f.doc.labels = map[int][]textpos.Position{}
			}
			f.doc.labels[idx] = append(f.doc.labels[idx], t.rng(i).Start)
		}
	}
}

// exit records the statement at token i as leaving the block it's in, when it's
// directly in one.
func (f *flowState) exit(t *tokens, i, target int) {
	block := f.current()
	if block < 0 || f.alternative > 0 {
		return
	}
	for idx := block; target >= 0 && idx != target; idx = f.doc.blocks[idx].parent {
		if f.doc.blocks[idx].loose {
			return
		}
	}
	prev := t.prev(i - 1)
	switch t.kind(prev) {
	case token.Semicolon, token.LeftBrace, token.RightBrace, token.OpenTag, token.CloseTag:
	case token.Colon:
		if !endsLabel(t, prev) {
			return
		}
	default:
		return
	}
	f.doc.exits = append(f.doc.exits, exitMark{at: t.rng(i).Start, block: block, target: target, again: t.kind(i) == token.Continue})
}

// opensAlternative reports whether the `:` at token i opens the body of an
// `if (…):`, `for (…):`, `foreach (…):`, `while (…):` or `switch (…):`. An
// `elseif (…):` goes on with one already open.
func opensAlternative(t *tokens, i int) bool {
	c := t.prev(i - 1)
	if c < 0 || t.kind(c) != token.RightParen {
		return false
	}
	open := t.matchingOpen(c)
	if open < 1 {
		return false
	}
	switch t.kind(open - 1) {
	case token.If, token.For, token.Foreach, token.While, token.Switch:
		return true
	}
	return false
}

// endsLabel reports whether the `:` at token i ends a `case …:` or `default:`.
func endsLabel(t *tokens, i int) bool {
	for i--; i >= 0; i-- {
		switch t.kind(i) {
		case token.Case, token.Default:
			return true
		case token.Semicolon, token.LeftBrace, token.RightBrace, token.Colon, token.Question, token.DoubleArrow, token.Else,
			token.If, token.ElseIf, token.For, token.Foreach, token.While, token.Switch:
			return false
		}
	}
	return false
}

func (f *flowState) innermost(kinds ...blockKind) int {
	for j := len(f.open) - 1; j >= 0; j-- {
		for _, k := range kinds {
			if f.doc.blocks[f.open[j]].kind == k {
				return f.open[j]
			}
		}
	}
	return -1
}

// blockOpener tells what opens the `{` at token i and, for an elseif or else,
// the block before it in its chain, and whether it's loose.
func (f *flowState) blockOpener(t *tokens, i int) (kind blockKind, chained int, loose bool) {
	kind, chained, kw := f.blockKeyword(t, i)
	switch kind {
	case blockOther, blockFinally:
		return kind, chained, true
	case blockElseIf, blockElse:
		return kind, chained, chained < 0 || f.doc.blocks[chained].loose
	}
	if before := t.prev(kw - 1); before >= 0 {
		switch t.kind(before) {
		case token.RightParen, token.Else, token.Do:
			loose = true
		}
	}
	return kind, chained, loose
}

// blockKeyword returns what opens the `{` at token i, the block before it in
// its chain and the token of the keyword.
func (f *flowState) blockKeyword(t *tokens, i int) (kind blockKind, chained, kw int) {
	prev := t.prev(i - 1)
	if prev < 0 {
		return blockOther, -1, -1
	}
	kw = prev
	if t.kind(prev) == token.RightParen {
		open := t.matchingOpen(prev)
		if open < 0 {
			return blockOther, -1, -1
		}
		kw = t.prev(open - 1)
	}
	if kw < 0 {
		return blockOther, -1, -1
	}
	switch word := t.kind(kw); {
	case word == token.If && kw != prev:
		// `else if (…) {` continues a chain like `elseif`.
		if e := t.prev(kw - 1); e >= 0 && t.kind(e) == token.Else {
			return blockElseIf, f.chainBefore(t, e), kw
		}
		return blockIf, -1, kw
	case word == token.ElseIf && kw != prev:
		return blockElseIf, f.chainBefore(t, kw), kw
	case word == token.Else && kw == prev:
		return blockElse, f.chainBefore(t, kw), kw
	case (word == token.While || word == token.For || word == token.Foreach) && kw != prev, word == token.Do && kw == prev:
		return blockLoop, -1, kw
	case word == token.Switch && kw != prev:
		return blockSwitch, -1, kw
	case word == token.Try && kw == prev:
		return blockTry, -1, kw
	case word == token.Finally && kw == prev:
		return blockFinally, -1, kw
	}
	return blockOther, -1, -1
}

// chainBefore returns the if or elseif block whose `}` comes right before the
// keyword at token kw, or -1.
func (f *flowState) chainBefore(t *tokens, kw int) int {
	c := t.prev(kw - 1)
	if c < 0 || t.kind(c) != token.RightBrace {
		return -1
	}
	if idx, ok := f.ifs[c]; ok {
		return idx
	}
	return -1
}

// containsAt reports whether block idx holds p, -1 being the whole file.
func (d *Document) containsAt(idx int, p textpos.Position) bool {
	if idx < 0 {
		return true
	}
	b := &d.blocks[idx]
	return positionBefore(b.open, p) && !positionBefore(b.close, p)
}

// innermostBlockAt returns the innermost block holding p, or -1. Blocks are
// recorded in the order they open, so it's the last one opening before p, or
// one around that.
func (d *Document) innermostBlockAt(p textpos.Position) int {
	i := sort.Search(len(d.blocks), func(i int) bool { return !positionBefore(d.blocks[i].open, p) }) - 1
	for i >= 0 && !d.containsAt(i, p) {
		i = d.blocks[i].parent
	}
	return i
}

// maxJumpsChecked bounds the jumps looked at between two writes: past it, a
// jump is taken to leave, which only keeps an earlier write reaching.
const maxJumpsChecked = 32

// leavesBetween reports whether a jump between from and to may leave that
// stretch: one that leaves a loop or switch begun before from or ended after
// to, or one whose target isn't known.
func (d *Document) leavesBetween(from, to textpos.Position) bool {
	lo := sort.Search(len(d.jumps), func(i int) bool { return positionBefore(from, d.jumps[i].at) })
	for n, j := range d.jumps[lo:] {
		if !positionBefore(j.at, to) {
			return false
		}
		if n >= maxJumpsChecked || j.block < 0 {
			return true
		}
		t := &d.blocks[j.block]
		if !positionBefore(from, t.open) || !positionBefore(t.close, to) {
			return true
		}
	}
	return false
}

// entersBetween reports whether a case label between from and to lets code in
// at to without passing from: a label of block idx, which holds from, or of a
// block around it.
func (d *Document) entersBetween(idx int, from, to textpos.Position) bool {
	if len(d.labels) == 0 {
		return false
	}
	for ; idx >= 0; idx = d.blocks[idx].parent {
		labels := d.labels[idx]
		k := sort.Search(len(labels), func(i int) bool { return positionBefore(from, labels[i]) })
		if k < len(labels) && positionBefore(labels[k], to) {
			return true
		}
	}
	return false
}

// tryBetween reports whether a block from idx outwards, up to the first that
// holds p, is a try block: an exception there may skip what follows it in the
// block and still reach p through a catch. So is one where p is in a finally
// block that idx isn't in, which runs whatever way its try and catches end.
func (d *Document) tryBetween(idx int, p textpos.Position) bool {
	from := idx
	for ; idx >= 0 && !d.containsAt(idx, p); idx = d.blocks[idx].parent {
		if d.blocks[idx].kind == blockTry {
			return true
		}
	}
	if idx == from {
		return false
	}
	for in := d.innermostBlockAt(p); in != idx; in = d.blocks[in].parent {
		if d.blocks[in].kind == blockFinally {
			return true
		}
	}
	return false
}

// exitFrom returns the first statement directly in block idx after from, a
// place in it, that leaves the block. Everything going on from there comes to it
// unless leavesBetween says otherwise.
func (d *Document) exitFrom(idx int, from textpos.Position) (exitMark, bool) {
	lo := sort.Search(len(d.exits), func(i int) bool { return !positionBefore(d.exits[i].at, from) })
	for n, e := range d.exits[lo:] {
		if n >= maxJumpsChecked || !d.containsAt(idx, e.at) {
			break
		}
		if e.block == idx {
			return e, true
		}
	}
	return exitMark{}, false
}

// Where a value written in a branch that leaves can still get to.
const (
	reachesOn = -2 // on to the read, as far as can be told
	reachesNo = -1 // nowhere the read is
)

// leavesBefore tells whether a value written at from, in block idx, is left
// behind on every way to p, by a statement that leaves a block around it: it's
// reachesNo then. When it can only get to p by a loop's next turn, it's that
// loop, the innermost one around p to turn; otherwise reachesOn.
func (d *Document) leavesBefore(idx int, from, p textpos.Position) int {
	if len(d.exits) == 0 {
		return reachesOn
	}
	for ; idx >= 0 && !d.containsAt(idx, p); idx = d.blocks[idx].parent {
		e, ok := d.exitFrom(idx, from)
		if !ok {
			continue
		}
		if e.target != leavesFunction && !d.containsAt(e.target, p) || d.leavesBetween(from, e.at) || d.tryBetween(idx, p) {
			return reachesOn
		}
		if e.target == leavesFunction {
			return reachesNo
		}
		loop := e.target
		if !e.again {
			loop = d.blocks[loop].parent
		}
		for loop >= 0 && d.blocks[loop].kind != blockLoop {
			loop = d.blocks[loop].parent
		}
		return loop
	}
	return reachesOn
}

// returnsFrom reports whether everything going on from from, a place in block
// idx, leaves the function without coming to p.
func (d *Document) returnsFrom(idx int, from, p textpos.Position) bool {
	e, ok := d.exitFrom(idx, from)
	return ok && e.target == leavesFunction && !d.leavesBetween(from, e.at) && !d.tryBetween(idx, p)
}

// effect is where a write's value comes from and from where on it holds.
type effect struct {
	rhs textpos.Position // where the value is read: reads there still see the previous one
	end textpos.Position // the end of the assignment, where the new value holds
	// statement is set when the assignment is a whole statement ended by `;`.
	statement bool
	// destructure is set for a variable written by `[…] = …` or `list(…) = …`,
	// whose value is one element of the right-hand side.
	destructure bool
	// foreach is set for a foreach variable, written at the start of each turn.
	foreach bool
}

// writeEffect returns the effect of the write to the variable at token i. An
// assignment takes effect at the end of its expression, so `$x = $x->next()`
// reads the previous value on its right; a foreach variable, or any other
// write, right after the variable.
func writeEffect(t *tokens, i int, foreach bool) effect {
	end := t.rng(i).End
	e := effect{rhs: end, end: end, foreach: foreach}
	op := t.next(i + 1)
	if foreach || op < 0 || !t.kind(op).IsAssignment() {
		return e
	}
	if start := t.next(op + 1); start >= 0 {
		e.rhs = t.rng(start).Start
	}
	startsStatement := startsStatement(t, i)
	depth := 0
	for j := op + 1; j < len(t.list); j++ {
		switch k := t.kind(j); {
		case opensBracket(k):
			depth++
			continue
		case closesBracket(k):
			if depth > 0 {
				depth--
				continue
			}
		case isStatementEnd(k):
			if depth > 0 {
				continue
			}
			e.statement = startsStatement && k == token.Semicolon
		case k == token.Comma:
			if depth > 0 {
				continue
			}
		default:
			continue
		}
		e.end = t.rng(j).Start
		return e
	}
	if n := len(t.list); n > 0 {
		e.end = t.rng(n - 1).End
	}
	return e
}

// startsStatement reports whether the variable at token i begins a statement:
// it follows the end of another, a brace, an open tag, a `case …:` or the
// condition of a braceless control structure.
func startsStatement(t *tokens, i int) bool {
	p := t.prev(i - 1)
	if p < 0 {
		return true
	}
	switch t.kind(p) {
	case token.Semicolon, token.CloseTag, token.LeftBrace, token.RightBrace, token.OpenTag, token.OpenTagWithEcho, token.Colon, token.RightParen, token.Else, token.Do:
		return true
	}
	return false
}

// isDynamicMemberName reports whether the variable at token i names a member,
// as in `$this->$key = …`, which assigns to the property, not to $key.
func isDynamicMemberName(t *tokens, i int) bool {
	p := t.prev(i - 1)
	return p >= 0 && isMemberAccess(t.kind(p))
}

// isShortCircuitOperand reports whether the write at token i is on the right
// of `&&`, `||`, `and`, `or`, `??` or a ternary `?`, possibly in parentheses,
// so it may not run.
func isShortCircuitOperand(t *tokens, i int) bool {
	p := t.prev(i - 1)
	for p >= 0 && t.kind(p) == token.LeftParen {
		p = t.prev(p - 1)
	}
	if p < 0 {
		return false
	}
	switch t.kind(p) {
	case token.Question, token.Coalesce, token.BooleanAnd, token.BooleanOr, token.And, token.Or:
		return true
	}
	return false
}

// takesEffectBy reports whether the value written here is written by pos.
func (r *Rebind) takesEffectBy(pos textpos.Position) bool {
	return !positionBefore(pos, r.effect.end)
}

// declEffectOrToken is the declaration's effect, which is the variable itself
// when the declaration isn't an assignment.
func (b *Binding) declEffectOrToken() effect {
	if b.declEffect.end == (textpos.Position{}) {
		return effect{rhs: b.Decl.End, end: b.Decl.End}
	}
	return b.declEffect
}

func (b *Binding) writeEffectOf(write int) effect {
	if write == DeclWrite {
		return b.declEffectOrToken()
	}
	return b.Rebinds[write].effect
}
