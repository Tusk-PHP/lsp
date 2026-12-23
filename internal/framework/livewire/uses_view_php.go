package livewire

import (
	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

// errorNames are the methods of `$errors` whose first argument is the name of
// what has the error: a property, for a component.
var errorNames = map[string]bool{"first": true, "has": true, "get": true, "hasAny": true, "missing": true}

// php adds the uses in the PHP of the view, but for the class it may start
// with.
func (f *finder) php() {
	doc := f.compile(f.name)
	markup := 0
	if class, ok := ClassSource(f.src); ok {
		markup = len(class)
	}
	// placed returns where a part of the view's virtual PHP is in the view.
	placed := func(start, end uint32) (blade.Span, bool) {
		at, ok := doc.TemplateOffset(int(start))
		return blade.Span{Start: at, End: at + int(end-start)}, ok && at >= markup
	}
	toks := lexer.Significant(lexer.LexSource(doc.PHP, token.Latest))
	text := func(i int) string { return toks[i].Text(doc.PHP) }
	kind := func(i int) token.Kind {
		if i >= len(toks) {
			return token.Invalid
		}
		return toks[i].Kind
	}
	for i := 0; i+2 < len(toks); i++ {
		if kind(i) != token.Variable || kind(i+1) != token.ObjectOperator && kind(i+1) != token.NullsafeObjectOperator {
			continue
		}
		called := kind(i+3) == token.LeftParen
		switch text(i) {
		case "$this":
			if at, ok := placed(toks[i+2].Start, toks[i+2].End); ok && f.named(text(i+2)) && called == (f.member.Symbol.Kind == symbols.KindMethod) {
				f.use(at, Use{}, func(class string) *symbols.Symbol { return f.own(class) })
			}
		case "$errors":
			if called && errorNames[text(i+2)] && kind(i+4) == token.ConstantString {
				if at, ok := placed(toks[i+4].Start+1, toks[i+4].End-1); ok {
					f.expression([]ref{stringPath(f.src, at)}, nil)
				}
			}
		}
	}
	if f.member.Symbol.Kind == symbols.KindProperty {
		f.variable(doc, toks, placed)
	}
}

// own returns the member of a class with the name and kind asked about,
// whether the page can use it or not: a view's `$this` can.
func (f *finder) own(class string) *symbols.Symbol {
	for _, m := range f.Index.ClassMembersNamed(class, f.name) {
		if m.Kind == f.member.Symbol.Kind {
			return m
		}
	}
	return nil
}

// compile returns the virtual PHP of the view, with a variable defined that
// it receives.
func (f *finder) compile(variable string) *blade.Document {
	opts := blade.CompileOptions{Vars: []blade.Var{{Name: variable}}, Defined: true, Braces: true}
	if f.Custom != nil {
		opts.Custom = f.Custom()
	}
	return blade.CompileWith(f.src, opts)
}

// variable adds the uses of the property as a variable of the view. Where the
// view gives a variable of that name a value of its own, as `@foreach` does,
// it is another.
func (f *finder) variable(doc *blade.Document, toks []lexer.Token, placed func(start, end uint32) (blade.Span, bool)) {
	if f.Given == nil {
		return
	}
	components, passed := f.Given(f.uri, f.name)
	received := Use{}
	mine := false
	for _, class := range components {
		if prop := property(f.Index, class.FQN, f.name); prop != nil && f.member.ownedBy(class) {
			if f.member.is(prop) {
				mine = true
			} else {
				received.Unsure = sharedView
			}
		}
	}
	if !mine {
		return
	}
	if passed {
		received.Unsure = "some of the code that renders this view passes it a `$" + f.name + "` of its own"
	}
	variables := scope.Collect(doc.PHP)
	var binding *scope.Binding
	for _, b := range variables.Bindings {
		// The header, which is no part of the view, defines it.
		if b.Name == "$"+f.name && b.Decl.Start.Line == 0 {
			binding = b
			break
		}
	}
	received.taken = func(name string) string {
		if variables.WouldMerge(binding, "$"+name) {
			return "`$" + name + "` is already used in the view"
		}
		return ""
	}
	lines := blade.NewLines(doc.PHP)
	blades := f.bladesOwn()
	for _, o := range variables.Occurrences(binding) {
		start := lines.Offset(o.Range.Start.Line, o.Range.Start.Character)
		at, ok := placed(uint32(start), uint32(lines.Offset(o.Range.End.Line, o.Range.End.Character)))
		if !ok || blades(at.Start) {
			continue
		}
		u := received
		switch reach := variables.ReachingAssignments(binding, o.Range.Start); {
		case reach.OnWrite && !binding.Rebinds[reach.Writes[0]].Conditional:
			continue
		case reach.OnWrite || reach.TooMany || len(reach.Writes) > 1 && reach.Writes[0] == scope.DeclWrite:
			u.Unsure = "the view may have given `$" + f.name + "` another value there"
		case len(reach.Writes) != 1 || reach.Writes[0] != scope.DeclWrite:
			continue
		}
		f.variableAt(at, o.Braced, u)
	}
	f.compacted(doc.PHP, toks, placed)
}

// variableAt adds a use of the variable, with its `$` unless it is `${name}`.
func (f *finder) variableAt(at blade.Span, braced bool, u Use) {
	if !braced {
		u.write = func(name string) string { return "$" + name }
		if short := at.Start > 1 && f.src[at.Start-1] == ':' && isSpace(f.src[at.Start-2]); short {
			// `:$count` is `:count="$count"`, and what it is given to keeps
			// its name, unless that is renamed too.
			attribute := attributeName(f.name)
			_, both := f.found[at]
			u.write = func(name string) string {
				if both {
					return "$" + name
				}
				return attribute + `="$` + name + `"`
			}
			if both {
				u.Range = rangeIn(f.lines, at)
				f.uses[f.found[at]] = u
				return
			}
		}
	}
	f.add(at, u)
}

// bladesOwn returns whether a variable at an offset is one that Blade itself
// defines there: `$message` in `@error`, `$loop` in a loop, `$value` in
// `@session` and `@context`.
func (f *finder) bladesOwn() func(offset int) bool {
	opens := map[string][]string{"message": {"error"}, "loop": {"foreach", "forelse"}, "value": {"session", "context"}}[f.name]
	var spans []blade.Span
	var open []int
	for _, n := range f.nodes {
		if n.Kind != blade.KindDirective {
			continue
		}
		for _, name := range opens {
			switch n.Name {
			case name:
				open = append(open, n.Span.End)
			case "end" + name:
				if len(open) > 0 {
					if len(open) == 1 {
						spans = append(spans, blade.Span{Start: open[0], End: n.Span.Start})
					}
					open = open[:len(open)-1]
				}
			}
		}
	}
	next := 0
	last := -1
	return func(offset int) bool {
		if offset < last {
			next = 0 // occurrences come by binding, not all in order
		}
		last = offset
		for next < len(spans) && spans[next].End <= offset {
			next++
		}
		return next < len(spans) && spans[next].Start <= offset
	}
}

// compacted adds the property where `compact('count')` passes the variable:
// what it is passed to reads the name too, so it can't be written another way.
func (f *finder) compacted(php string, toks []lexer.Token, placed func(start, end uint32) (blade.Span, bool)) {
	for i := 0; i+1 < len(toks); i++ {
		if toks[i+1].Kind != token.LeftParen || !token.EqualFold(toks[i].Text(php), "compact") {
			continue
		}
		for i += 2; i < len(toks) && toks[i].Kind != token.RightParen; i++ {
			if toks[i].Kind != token.ConstantString || php[toks[i].Start+1:toks[i].End-1] != f.name {
				continue
			}
			if at, ok := placed(toks[i].Start+1, toks[i].End-1); ok {
				f.add(at, Use{Unsure: "compact() passes it on under its name"})
			}
		}
	}
}

// MemberAt returns the member of a component that the name at pos of a view
// is, in the markup or as a variable, and where the name is. ok is false for
// any other name, for an array's key, and for one Livewire provides.
func (v *Views) MemberAt(uri, src string, pos textpos.Position) (member *symbols.Symbol, at textpos.Range, ok bool) {
	if v == nil {
		return nil, at, false
	}
	if t, ok := v.TargetAt(uri, src, pos); ok {
		if t.Symbol == nil || t.Item {
			return nil, at, false
		}
		// An attribute may be for a parameter of mount() that has the name of
		// a property.
		at, ok = v.usedAt(uri, src, t.Symbol, t.Range)
		return t.Symbol, at, ok
	}
	name, ok := variableAt(src, blade.NewLines(src).Offset(pos.Line, pos.Character))
	if !ok || v.Given == nil {
		return nil, at, false
	}
	components, _ := v.Given(uri, name)
	for _, class := range components {
		if prop := property(v.Index, class.FQN, name); prop != nil {
			at, ok = v.usedAt(uri, src, prop, textpos.Range{Start: pos, End: pos})
			return prop, at, ok
		}
	}
	return nil, at, false
}

// usedAt returns the use of a member in a view that is within a range, or has
// it within.
func (v *Views) usedAt(uri, src string, sym *symbols.Symbol, in textpos.Range) (textpos.Range, bool) {
	for _, u := range v.Uses(uri, src, Member{Symbol: sym, Family: v.Index.MemberFamily(sym)}) {
		if at := u.Range; at.Start.Line == in.Start.Line && at.Start.Character <= in.End.Character && in.Start.Character <= at.End.Character {
			return at, true
		}
	}
	return textpos.Range{}, false
}

// variableAt returns the name of the variable at an offset, without `$`.
func variableAt(src string, offset int) (string, bool) {
	if offset < 0 || offset > len(src) {
		return "", false
	}
	start, end := offset, offset
	for start > 0 && isNameByte(src[start-1]) && src[start-1] != '$' {
		start--
	}
	for end < len(src) && isNameByte(src[end]) && src[end] != '$' {
		end++
	}
	if start == end && end < len(src) && src[end] == '$' {
		// Just before it.
		for start, end = end+1, end+1; end < len(src) && isNameByte(src[end]) && src[end] != '$'; end++ {
		}
	}
	return src[start:end], start < end && start > 0 && src[start-1] == '$'
}
