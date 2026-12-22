package symfony

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

// twigFrame holds the variables a tag declares until its end tag.
type twigFrame struct {
	tag  string // the tag that opened it; "" for the template itself
	vars []TwigVar
	// own frames keep what is set in them: a block, a with, a macro. The
	// others let a variable of the frame below be set again.
	own bool
	// alone frames see none of the variables below them, only the globals.
	alone bool
}

// twigScope is what a place in a template can read: the variables it's
// passed, those the tags before that place declare, and the globals.
type twigScope struct {
	types   *TwigTypes
	r       *resolve.Resolver
	uri     string
	lines   ast.Lines
	globals []TwigVar
	frames  []twigFrame
}

// scopeAt reads the template src up to pos, and returns the tag pos is in,
// what can be read there and its offset.
func (t *TwigTypes) scopeAt(r *resolve.Resolver, uri, src string, pos textpos.Position) (scope *twigScope, tag twigTag, offset int, ok bool) {
	if t == nil {
		return nil, twigTag{}, 0, false
	}
	lines := ast.NewLines(src)
	off, _ := lines.Offset(pos.Line, pos.Character, len(src))
	offset = int(off)
	inTag := false
	var before []twigTag
	scanTwig(src, func(found twigTag) bool {
		if found.start > offset {
			return false
		}
		if offset <= found.end {
			tag, inTag = found, true
			return false
		}
		if found.block {
			before = append(before, found)
		}
		return true
	})
	if !inTag {
		return nil, twigTag{}, 0, false
	}
	s := &twigScope{
		types: t, r: r, uri: uri, lines: lines, globals: t.globals(),
		frames: []twigFrame{{vars: slices.Clone(t.passed(r, uri)), own: true}},
	}
	for _, b := range before {
		s.apply(b)
	}
	return s, tag, offset, true
}

// lookup finds the variable a name reads.
func (s *twigScope) lookup(name string) (TwigVar, bool) {
	for i := len(s.frames) - 1; i >= 0; i-- {
		if at := varNamed(s.frames[i].vars, name); at >= 0 {
			return s.frames[i].vars[at], true
		}
		if s.frames[i].alone {
			break
		}
	}
	if at := varNamed(s.globals, name); at >= 0 {
		return s.globals[at], true
	}
	return TwigVar{}, false
}

// visible lists the variables that can be read, the nearest first.
func (s *twigScope) visible() []TwigVar {
	var out []TwigVar
	add := func(vars []TwigVar) {
		for _, v := range vars {
			if varNamed(out, v.Name) < 0 {
				out = append(out, v)
			}
		}
	}
	for i := len(s.frames) - 1; i >= 0; i-- {
		add(s.frames[i].vars)
		if s.frames[i].alone {
			break
		}
	}
	add(s.globals)
	return out
}

func varNamed(vars []TwigVar, name string) int {
	return slices.IndexFunc(vars, func(v TwigVar) bool { return v.Name == name })
}

// apply declares what a block tag does, and opens or ends its frame.
func (s *twigScope) apply(tag twigTag) {
	name := tag.name()
	n := len(tag.toks)
	switch name {
	case "if":
		s.open(twigFrame{tag: name})
	case "else":
		// What a loop with nothing to loop over renders has no loop variables.
		if top := &s.frames[len(s.frames)-1]; top.tag == "for" {
			top.vars = nil
		}
	case "for":
		s.open(twigFrame{tag: name, vars: s.loopVars(tag)})
	case "set":
		s.set(tag)
	case "block":
		if n == 2 { // one with its content in the tag has no end tag
			s.open(twigFrame{tag: name, own: true})
		}
	case "with":
		s.open(s.passing(tag, 1))
	case "embed":
		s.open(s.passing(tag, tag.index("with")+1))
	case "macro":
		f := twigFrame{tag: name, own: true, alone: true}
		for i := 2; i < n; i++ {
			if tag.isMacroArg(i) {
				f.vars = append(f.vars, s.declared(tag, i, resolve.ResolvedType{}))
			}
		}
		s.open(f)
	case "import":
		if tag.is(n-2, "as") && tag.isName(n-1) {
			s.assign(s.declared(tag, n-1, resolve.ResolvedType{}))
		}
	default:
		if opened, ok := strings.CutPrefix(name, "end"); ok {
			s.end(opened)
		}
	}
}

func (s *twigScope) open(f twigFrame) { s.frames = append(s.frames, f) }

// end leaves the innermost frame a tag opened, with any inside it whose own
// end is missing.
func (s *twigScope) end(tag string) {
	for i := len(s.frames) - 1; i > 0; i-- {
		if s.frames[i].tag == tag {
			s.frames = s.frames[:i]
			return
		}
	}
}

// declared is the variable token i of a tag declares.
func (s *twigScope) declared(tag twigTag, i int, typ resolve.ResolvedType) TwigVar {
	return TwigVar{Name: tag.text(i), Type: knownType(typ), Sites: []TwigSite{{URI: s.uri, Range: s.rangeOf(tag, i)}}}
}

func (s *twigScope) rangeOf(tag twigTag, i int) textpos.Range {
	return rangeOf(s.lines, tag.toks[i].start, tag.toks[i].end)
}

// loopVars are the variables of `for value in …` or `for key, value in …`,
// and `loop`.
func (s *twigScope) loopVars(tag twigTag) []TwigVar {
	in := tag.index("in")
	if in < 2 || !tag.isName(1) {
		return nil
	}
	key, value, _ := s.r.IterableTypes(s.expr(tag, in+1, len(tag.toks)))
	vars := []TwigVar{s.declared(tag, 1, value)}
	if in == 4 && tag.is(2, ",") && tag.isName(3) {
		vars = []TwigVar{s.declared(tag, 1, key), s.declared(tag, 3, value)}
	}
	return append(vars, TwigVar{Name: "loop", Type: twigLoop})
}

// twigLoop is the `loop` variable of a for.
var twigLoop = func() resolve.ResolvedType {
	integer, boolean := resolve.ResolvedType{FQN: "int"}, resolve.ResolvedType{FQN: "bool"}
	return resolve.ArrayShape([]resolve.ShapeEntry{
		{Key: "index", Type: integer}, {Key: "index0", Type: integer},
		{Key: "revindex", Type: integer}, {Key: "revindex0", Type: integer},
		{Key: "first", Type: boolean}, {Key: "last", Type: boolean},
		{Key: "length", Type: integer}, {Key: "parent", Type: resolve.ResolvedType{FQN: "array"}},
	})
}()

// set declares the names of `set a = …`, `set a, b = …, …` or
// `set a %}…{% endset`.
func (s *twigScope) set(tag twigTag) {
	eq := tag.index("=")
	if eq < 0 {
		if len(tag.toks) == 2 && tag.isName(1) {
			s.assign(s.declared(tag, 1, resolve.ResolvedType{FQN: `Twig\Markup`}))
		}
		return
	}
	values := tag.split(eq+1, len(tag.toks))
	var vars []TwigVar
	for i := 1; i < eq; i += 2 {
		var typ resolve.ResolvedType
		if n := i / 2; n < len(values) {
			typ = s.expr(tag, values[n][0], values[n][1])
		}
		if tag.isName(i) {
			vars = append(vars, s.declared(tag, i, typ))
		}
	}
	for _, v := range vars {
		s.assign(v)
	}
}

// assign gives a variable a value. One that is set again where the tag may
// not run, in an if or a loop, can still have the value it had.
func (s *twigScope) assign(v TwigVar) {
	top := len(s.frames) - 1
	for i := top; i >= 0; i-- {
		f := &s.frames[i]
		if at := varNamed(f.vars, v.Name); at >= 0 {
			if i < top {
				old := f.vars[at]
				v.Type = resolve.MakeUnion([]resolve.ResolvedType{old.Type, v.Type}, false)
				v.Sites = append(slices.Clone(old.Sites), v.Sites...)
			}
			f.vars[at] = v
			return
		}
		if f.own {
			break
		}
	}
	// What an if sets stays set after it.
	for top > 0 && s.frames[top].tag == "if" {
		top--
	}
	s.frames[top].vars = append(s.frames[top].vars, v)
}

// passing is the frame of a tag that passes variables to what is in it, an
// expression at token from: `with { a: 1 } only`.
func (s *twigScope) passing(tag twigTag, from int) twigFrame {
	f := twigFrame{tag: tag.name(), own: true}
	end := len(tag.toks)
	if tag.is(end-1, "only") {
		end--
		f.alone = true
	}
	if from == 0 {
		return f // an embed with no `with`
	}
	for _, field := range s.expr(tag, from, end).Fields {
		if !isTwigVarName(field.Key) {
			continue
		}
		v := TwigVar{Name: field.Key, Type: knownType(field.Type)}
		for i := from; i < end; i++ {
			if tag.isKey(i) && strings.Trim(tag.text(i), `'"`) == field.Key {
				v.Sites = []TwigSite{{URI: s.uri, Range: s.rangeOf(tag, i)}}
				break
			}
		}
		f.vars = append(f.vars, v)
	}
	return f
}

// expr types tokens from to end of a tag. Only variables, their members,
// literals and what is in brackets have a known type: an operator, a filter
// or a function gives an empty one.
func (s *twigScope) expr(tag twigTag, from, end int) resolve.ResolvedType {
	typ, next := s.operand(tag, from, end)
	if next != end {
		return resolve.ResolvedType{}
	}
	return typ
}

// operand types the operand at token i with the members read from it, and
// returns the token after it.
func (s *twigScope) operand(tag twigTag, i, end int) (resolve.ResolvedType, int) {
	if i >= end {
		return resolve.ResolvedType{}, i
	}
	typ, i := s.primary(tag, i, end)
	for i < end {
		switch {
		case tag.isAccess(i) && i+1 < end:
			name := tag.text(i + 1)
			i += 2
			closing := -1
			if i < end && tag.is(i, "(") {
				closing = tag.closing(i, end)
			}
			_, typ = s.member(typ, name, closing > 0)
			if closing > 0 {
				i = closing + 1
			}
		case tag.is(i, "["):
			closing := tag.closing(i, end)
			if closing < 0 {
				return resolve.ResolvedType{}, i
			}
			typ = s.subscript(typ, tag, i+1, closing)
			i = closing + 1
		default:
			return typ, i
		}
	}
	return typ, i
}

func (s *twigScope) primary(tag twigTag, i, end int) (resolve.ResolvedType, int) {
	text := tag.text(i)
	switch tag.toks[i].kind {
	case twigString:
		return resolve.ResolvedType{FQN: "string"}, i + 1
	case twigNumber:
		if strings.Contains(text, ".") {
			return resolve.ResolvedType{FQN: "float"}, i + 1
		}
		return resolve.ResolvedType{FQN: "int"}, i + 1
	case twigName:
		if i+1 < end && tag.is(i+1, "(") {
			if closing := tag.closing(i+1, end); closing > 0 {
				return resolve.ResolvedType{}, closing + 1
			}
			return resolve.ResolvedType{}, i
		}
		if text == "true" || text == "false" {
			return resolve.ResolvedType{FQN: "bool"}, i + 1
		}
		if tag.arrowParam(i) {
			return resolve.ResolvedType{}, i + 1
		}
		v, _ := s.lookup(text)
		return v.Type, i + 1
	}
	closing := tag.closing(i, end)
	if closing < 0 {
		return resolve.ResolvedType{}, i
	}
	var typ resolve.ResolvedType
	switch text {
	case "(":
		typ = s.expr(tag, i+1, closing)
	case "[":
		typ = s.list(tag, i+1, closing)
	case "{":
		typ = s.hash(tag, i+1, closing)
	}
	return typ, closing + 1
}

// maxTwigTypeSize bounds, in bytes as written, the types put in one that a
// template builds. One built out of itself, `{% set a = { x: a, y: a } %}`,
// would double each time.
const maxTwigTypeSize = 4096

// tooBig counts typ in size, and reports whether they pass the bound.
func tooBig(size *int, typ resolve.ResolvedType) bool {
	*size += len(typ.FullString())
	return *size > maxTwigTypeSize
}

func (s *twigScope) list(tag twigTag, from, end int) resolve.ResolvedType {
	var values []resolve.ResolvedType
	size := 0
	for _, item := range tag.split(from, end) {
		v := s.expr(tag, item[0], item[1])
		if v.IsEmpty() || tooBig(&size, v) {
			return resolve.ResolvedType{FQN: "array"}
		}
		values = append(values, v)
	}
	if len(values) == 0 {
		return resolve.ResolvedType{FQN: "array"}
	}
	return resolve.ResolvedType{FQN: "array", Params: []resolve.ResolvedType{{FQN: "int"}, resolve.MakeUnion(values, false)}}
}

func (s *twigScope) hash(tag twigTag, from, end int) resolve.ResolvedType {
	var fields []resolve.ShapeEntry
	size := 0
	for _, item := range tag.split(from, end) {
		if !tag.isKey(item[0]) {
			continue // computed or spread
		}
		value := item[0] // `{ name }` is `{ name: name }`
		if item[1] > item[0]+1 {
			value += 2
		}
		typ := s.expr(tag, value, item[1])
		if tooBig(&size, typ) {
			typ = resolve.ResolvedType{}
		}
		fields = append(fields, resolve.ShapeEntry{Key: strings.Trim(tag.text(item[0]), `'"`), Type: typ})
	}
	if len(fields) == 0 {
		return resolve.ResolvedType{FQN: "array"}
	}
	return resolve.ArrayShape(fields)
}

func (s *twigScope) subscript(typ resolve.ResolvedType, tag twigTag, from, end int) resolve.ResolvedType {
	if end == from+1 && tag.toks[from].kind != twigName {
		_, typ = s.member(typ, strings.Trim(tag.text(from), `'"`), false)
		return typ
	}
	var parts []resolve.ResolvedType
	for _, part := range typ.Parts() {
		if len(part.Fields) == 0 {
			parts = append(parts, s.r.OffsetType(part, ""))
		}
	}
	return knownType(resolve.MakeUnion(parts, false))
}

// index is the token that is the operator or word s, or -1.
func (t twigTag) index(s string) int {
	for i := range t.toks {
		if t.is(i, s) {
			return i
		}
	}
	return -1
}

func (t twigTag) isAccess(i int) bool { return t.is(i, ".") || t.is(i, "?.") }

// closing is the bracket that closes the one at token i, or -1.
func (t twigTag) closing(i, end int) int {
	depth := 0
	for ; i < end; i++ {
		switch t.text(i) {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			if depth--; depth <= 0 {
				return i
			}
		}
		if depth == 0 {
			return -1 // not a bracket
		}
	}
	return -1
}

// opening is the innermost bracket open before token i, or -1.
func (t twigTag) opening(i int) int {
	depth := 0
	for i--; i >= 0; i-- {
		switch t.text(i) {
		case ")", "]", "}":
			depth++
		case "(", "[", "{":
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return -1
}

// split returns the items between commas in tokens from to end.
func (t twigTag) split(from, end int) [][2]int {
	var items [][2]int
	start := from
	for i := from; i <= end; i++ {
		if i < end && !t.is(i, ",") {
			if closing := t.closing(i, end); closing > 0 {
				i = closing
			}
			continue
		}
		if i > start {
			items = append(items, [2]int{start, i})
		}
		start = i + 1
	}
	return items
}

// isKey reports whether token i is a key of a hash: `{ key: …, 'key': … }`,
// or a variable that names its own key, `{ key }`.
func (t twigTag) isKey(i int) bool {
	if i < 1 || i >= len(t.toks) || t.toks[i].kind != twigName && t.toks[i].kind != twigString {
		return false
	}
	if !t.is(i-1, "{") && !(t.is(i-1, ",") && t.is(t.opening(i), "{")) {
		return false
	}
	return t.is(i+1, ":") || t.isName(i) && (t.is(i+1, ",") || t.is(i+1, "}"))
}

// isMacroArg reports whether token i of a macro tag is one of its arguments.
func (t twigTag) isMacroArg(i int) bool {
	return t.isName(i) && t.opening(i) == 2 && (t.is(i-1, "(") || t.is(i-1, ","))
}

// arrowParam reports whether the name at token i is a parameter of an arrow
// function, or read in one's body: `p => p.price`, `(a, b) => a <=> b`.
func (t twigTag) arrowParam(i int) bool {
	name := t.text(i)
	for a := range t.toks {
		if !t.is(a, "=>") {
			continue
		}
		if t.is(a-1, name) {
			return true
		}
		if t.is(a-1, ")") {
			for p := t.opening(a-1) + 1; p < a-1; p++ {
				if t.is(p, name) {
					return true
				}
			}
		}
	}
	return false
}
