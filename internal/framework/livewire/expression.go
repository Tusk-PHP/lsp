package livewire

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/parser"
)

// An attribute's value is JavaScript, of which only what names the
// component's members is read: names, calls and strings. Everything is read
// in one pass over the tokens, with a stack for the brackets, so the cost
// grows with the length of the value whatever is in it.

type tokenKind int

const (
	tokName   tokenKind = iota
	tokString           // '…' or "…"; its span leaves out the quotes
	tokValue            // a number, a template string, a regular expression, or what Blade renders
	tokPunct
)

type jsToken struct {
	kind  tokenKind
	span  blade.Span
	punct byte // `.` for `?.` too, and `,` for a spread's `...`
	open  bool // a string with no closing quote
}

// tokens splits src[span] into tokens. What Blade renders in it is one
// value. An echo that isn't closed ends the reading, as what follows it isn't
// JavaScript: whole is then false.
func tokens(src string, span blade.Span, nodes []blade.Node) (out []jsToken, whole bool) {
	m := markupAt(src, nodes, span.Start)
	divides := 0 // up to where a slash is known to start no regular expression
	add := func(kind tokenKind, start, end int) {
		out = append(out, jsToken{kind: kind, span: blade.Span{Start: start, End: end}})
	}
	// braces counts, for each template string being read, the braces open in
	// its `${…}`, innermost last.
	var braces []int
	template := func(i int) int {
		start := i
		end, code := m.template(i+1, span.End)
		add(tokValue, start, end)
		if code {
			// What `${…}` holds is read as an argument is.
			out = append(out, jsToken{kind: tokPunct, span: blade.Span{Start: end, End: end + 2}, punct: '('})
			braces = append(braces, 0)
			end += 2
		}
		return end
	}
	for i := span.Start; i < span.End; {
		if end, ok := m.skip(i); ok {
			add(tokValue, i, min(end, span.End))
			i = end
			continue
		}
		c, start := src[i], i
		next := byte(0)
		if i+1 < span.End {
			next = src[i+1]
		}
		switch {
		case isSpace(c):
			i++
		case c == '{' && next == '{':
			return out, false
		case isNameByte(c) && !isDigit(c):
			for i < span.End && isNameByte(src[i]) {
				i++
			}
			add(tokName, start, i)
		case isDigit(c):
			for i < span.End && (isNameByte(src[i]) || src[i] == '.') {
				i++
			}
			add(tokValue, start, i)
		case c == '\'' || c == '"':
			end := m.quoted(i, span.End)
			out = append(out, jsToken{kind: tokString, span: blade.Span{Start: i + 1, End: end}, open: end >= span.End || src[end] != c})
			i = min(end+1, span.End)
		case c == '`':
			i = template(i)
		case c == '}' && len(braces) > 0 && braces[len(braces)-1] == 0:
			braces = braces[:len(braces)-1]
			out = append(out, jsToken{kind: tokPunct, span: blade.Span{Start: i, End: i}, punct: ')'})
			i = template(i)
		case c == '/' && next == '/':
			for i < span.End && src[i] != '\n' {
				i++
			}
		case c == '/' && next == '*':
			i = min(after(src[:span.End], "*/", i+2), span.End)
		case c == '/' && i >= divides && !endsOperand(src, out):
			var closed bool
			if i, closed = regexEnd(src, i, span.End); !closed {
				i, divides = start+1, i
				continue
			}
			add(tokValue, start, i)
		default:
			punct := c
			if n := len(braces); n > 0 && c == '{' {
				braces[n-1]++
			} else if n > 0 && c == '}' {
				braces[n-1]--
			}
			switch {
			case c == '?' && next == '.':
				punct = '.'
				i++
			case c == '.' && strings.HasPrefix(src[i:span.End], "..."):
				punct = ','
				i += 2
			}
			i++
			out = append(out, jsToken{kind: tokPunct, span: blade.Span{Start: start, End: i}, punct: punct})
		}
	}
	return out, true
}

// template returns where the text of a template string that goes on at i ends:
// past its closing quote, at a `${` (code is then true), or at end.
func (m *markup) template(i, end int) (at int, code bool) {
	for ; i < end; i++ {
		if past, ok := m.skip(i); ok {
			i = past - 1
			continue
		}
		switch m.src[i] {
		case '`':
			return i + 1, false
		case '$':
			if i+1 < end && m.src[i+1] == '{' {
				return i, true
			}
		case '\\':
			i++
		}
	}
	return end, false
}

// quoted returns the offset of the quote that closes the one at i, or where
// the string ends without it: at end, or at the line's end.
func (m *markup) quoted(i, end int) int {
	quote := m.src[i]
	for i++; i < end; i++ {
		if past, ok := m.skip(i); ok {
			i = past - 1
			continue
		}
		switch c := m.src[i]; {
		case c == quote, c == '\n':
			return i
		case c == '\\':
			i++
		}
	}
	return end
}

// regexEnd returns the end of the regular expression that starts at i, or the
// end of the line when nothing closes it there.
func regexEnd(src string, i, end int) (int, bool) {
	class := false
	k := i + 1
	for ; k < end && src[k] != '\n'; k++ {
		switch c := src[k]; {
		case c == '\\':
			k++
		case c == '[':
			class = true
		case c == ']':
			class = false
		case c == '/' && !class:
			return k + 1, true
		}
	}
	return min(k, end), false
}

// endsOperand reports whether the last token ends a value, after which `/`
// divides and nothing new can start.
func endsOperand(src string, toks []jsToken) bool {
	if len(toks) == 0 {
		return false
	}
	switch t := toks[len(toks)-1]; t.kind {
	case tokName:
		return !keywords[src[t.span.Start:t.span.End]]
	case tokPunct:
		return t.punct == ')' || t.punct == ']' || t.punct == '}' || t.punct == '.'
	}
	return true
}

// keywords are JavaScript's words that a value can follow.
var keywords = map[string]bool{
	"return": true, "await": true, "typeof": true, "new": true, "if": true, "else": true, "in": true, "of": true,
	"case": true, "delete": true, "void": true, "throw": true, "instanceof": true, "do": true, "yield": true,
	"let": true, "const": true, "var": true, "for": true, "while": true, "function": true, "async": true,
}

// notMembers are the names Livewire leaves alone in an action; any other is
// read from `$wire`.
var notMembers = map[string]bool{
	"JSON": true, "true": true, "false": true, "null": true, "undefined": true, "this": true, "$event": true,
}

// language is what names mean in an attribute's value.
type language int

const (
	// actionLanguage is an expression in which `save()` is `$wire.save()`.
	actionLanguage language = iota
	// alpineLanguage is one in which only `$wire` leads to the component.
	alpineLanguage
	// targetLanguage is wire:target's list of methods and properties.
	targetLanguage
	// pathLanguage is wire:model's property path.
	pathLanguage
)

// segment is one name of a path. unknown is set when Blade renders some of it.
type segment struct {
	span    blade.Span
	name    string
	unknown bool
}

type refKind int

const (
	refMember refKind = iota // `save()`, `$wire.form.title`
	refPath                  // a property path in a string: `$set('form.title')`
	refMethod                // a method's name in a string: `$call('save')`
)

// ref is a path that starts at the component.
type ref struct {
	kind   refKind
	segs   []segment
	called bool // the last segment is called
	// statement is set when the path starts a statement of an action, where
	// a call is what one writes.
	statement bool
	explicit  bool // written after `$wire`
}

// bracket is an open bracket of an expression.
type bracket struct {
	char   byte
	callee int // the ref being called, or -1
	commas int
}

// expression is what an attribute's value says about the component.
type expression struct {
	toks []jsToken
	refs []ref
	// open are the brackets still open at the end.
	open  []bracket
	whole bool // see tokens
}

func readExpression(src string, span blade.Span, nodes []blade.Node, lang language) expression {
	if lang == pathLanguage {
		return expression{refs: []ref{{kind: refPath, segs: readPath(src, span, nodes)}}, whole: true}
	}
	var e expression
	e.toks, e.whole = tokens(src, span, nodes)
	text := func(t jsToken) string { return src[t.span.Start:t.span.End] }
	callee := -1 // the ref the last token ends
	for i := 0; i < len(e.toks); i++ {
		t, called := e.toks[i], callee
		callee = -1
		if t.kind == tokValue && text(t) == "@this" {
			t.kind = tokName // Blade's directive for `$wire`
		}
		switch t.kind {
		case tokPunct:
			e.punct(t.punct, called)
		case tokString:
			if n := len(e.open); n > 0 && e.open[n-1].callee >= 0 && e.open[n-1].commas == 0 && e.toks[i-1].punct == '(' {
				to := &e.refs[e.open[n-1].callee]
				if arg, ok := stringArgument(to); ok {
					if arg == refMethod {
						e.refs = append(e.refs, ref{kind: refMethod, segs: []segment{{span: t.span, name: text(t)}}})
					} else {
						e.refs = append(e.refs, ref{kind: refPath, segs: readPath(src, t.span, nodes)})
					}
				}
			}
		case tokName:
			name := text(t)
			explicit := name == "$wire" || name == "@this"
			if !explicit && (lang == alpineLanguage || notMembers[name] || keywords[name] && !e.standsAlone(i) || i > 0 && e.toks[i-1].punct == '.' || e.punctAt(i+1) == ':' && e.isKey(i)) {
				continue
			}
			r := ref{statement: e.startsStatement(i), explicit: explicit}
			if !explicit {
				r.segs = append(r.segs, segment{span: t.span, name: name})
			}
			i = e.path(src, i, &r)
			if len(r.segs) == 0 {
				continue
			}
			r.called = e.punctAt(i+1) == '('
			e.refs = append(e.refs, r)
			callee = len(e.refs) - 1
		}
	}
	return e
}

// punct keeps the open brackets, and the arguments of each.
func (e *expression) punct(c byte, callee int) {
	switch c {
	case '(':
		e.open = append(e.open, bracket{char: c, callee: callee})
	case '[', '{':
		e.open = append(e.open, bracket{char: c, callee: -1})
	case ')', ']', '}':
		if len(e.open) > 0 {
			e.open = e.open[:len(e.open)-1]
		}
	case ',':
		if len(e.open) > 0 {
			e.open[len(e.open)-1].commas++
		}
	}
}

func (e *expression) punctAt(i int) byte {
	if i < 0 || i >= len(e.toks) {
		return 0
	}
	return e.toks[i].punct
}

// isKey reports whether the name at i, followed by `:`, is an object's key
// and not a branch of `a ? b : c`.
func (e *expression) isKey(i int) bool {
	c := e.punctAt(i - 1)
	return c == '{' || c == ','
}

// standsAlone reports whether the word at i is all of a statement, or called:
// Livewire then takes even a word of JavaScript for a member, as in
// `wire:click="delete"`.
func (e *expression) standsAlone(i int) bool {
	if !e.startsStatement(i) {
		return false
	}
	c := e.punctAt(i + 1)
	return i+1 == len(e.toks) || c == '(' || c == ',' || c == ';'
}

// startsStatement reports whether token i starts a statement of an action.
func (e *expression) startsStatement(i int) bool {
	if i == 0 {
		return true
	}
	c := e.punctAt(i - 1)
	return c == ';' || c == ',' && len(e.open) == 0
}

// path reads the rest of the path token i starts, `.form.title` or
// `['title']`, and returns the last token of it. A dot with nothing after it
// yet is a segment with no name.
func (e *expression) path(src string, i int, r *ref) int {
	for {
		switch e.punctAt(i + 1) {
		case '.':
			i++
			dot := e.toks[i].span.End
			if i+1 == len(e.toks) || e.toks[i+1].kind != tokName {
				r.segs = append(r.segs, segment{span: blade.Span{Start: dot, End: dot}})
				return i
			}
			i++
		case '[':
			if i+3 >= len(e.toks) || e.toks[i+2].kind != tokString || e.punctAt(i+3) != ']' {
				return i
			}
			s := e.toks[i+2]
			r.segs = append(r.segs, segment{span: s.span, name: src[s.span.Start:s.span.End]})
			i += 3
			continue
		default:
			return i
		}
		s := e.toks[i].span
		r.segs = append(r.segs, segment{span: s, name: src[s.Start:s.End]})
	}
}

// readPath splits a property path, `form.title` or `items[0].name`, into its
// names.
func readPath(src string, span blade.Span, nodes []blade.Node) []segment {
	m := markupAt(src, nodes, span.Start)
	segs := []segment{{span: blade.Span{Start: span.Start, End: span.Start}}}
read:
	for i := span.Start; i < span.End; {
		last := &segs[len(segs)-1]
		if end, ok := m.skip(i); ok {
			i = min(end, span.End)
			last.span.End, last.unknown = i, true
			continue
		}
		switch c := src[i]; c {
		case '{':
			// An echo that isn't closed yet: what follows is PHP.
			last.span.End, last.unknown = span.End, true
			break read
		case '.', '[':
			segs = append(segs, segment{span: blade.Span{Start: i + 1, End: i + 1}})
		case ']':
		case '\'', '"':
			if last.span.Start == i {
				last.span = blade.Span{Start: i + 1, End: i + 1}
			}
		default:
			last.span.End = i + 1
		}
		i++
	}
	for i := range segs {
		s := &segs[i]
		s.name = src[s.span.Start:s.span.End]
	}
	return segs
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func isNameByte(c byte) bool { return c == '$' || parser.IsIdentByte(c) }
