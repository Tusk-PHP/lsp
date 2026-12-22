package livewire

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// TargetAt says which member a name in a view is; Uses is the same question
// the other way round. Both read names the same way.

// Uses returns every place in a view that names a member: in its `wire:`
// attributes and its scripts, as a variable or through `$this`, in the
// directives that take a property's name, and on the tags of the component.
func (v *Views) Uses(uri, src string, m Member) []Use {
	f := &finder{Views: v, member: m, name: m.Name(), uri: uri, src: src, nodes: v.nodes(src), lines: blade.NewLines(src), found: map[blade.Span]int{}}
	if v.Renderers != nil && m.Parameter == "" {
		f.owners = slices.DeleteFunc(v.Renderers(uri), func(class *symbols.Symbol) bool { return !m.ownedBy(class) })
	}
	f.markup()
	f.directives()
	if len(f.owners) > 0 {
		f.php()
	}
	return f.uses
}

// MayUse is a cheap test of whether a view may name a member the way only
// markup does: an attribute writes `openAll` as `open-all`.
func (m Member) MayUse(src string) bool {
	attribute := attributeName(m.Name())
	return attribute != m.Name() && strings.Contains(src, attribute)
}

// finder finds the uses of one member in one view.
type finder struct {
	*Views
	member Member
	name   string // without `$`
	uri    string
	src    string
	nodes  []blade.Node
	lines  blade.Lines
	// owners are the components that render the view.
	owners []*symbols.Symbol
	uses   []Use
	found  map[blade.Span]int // where each use is in uses
	// tag and tagClass are the last `<livewire:…>` tag looked up.
	tag      blade.Span
	tagClass *symbols.Symbol
}

func (f *finder) add(at blade.Span, u Use) {
	if _, dup := f.found[at]; dup {
		return
	}
	u.Range = rangeIn(f.lines, at)
	f.found[at] = len(f.uses)
	f.uses = append(f.uses, u)
}

// named reports whether text may be the member's name.
func (f *finder) named(text string) bool {
	return text == f.name || f.member.Symbol.Kind == symbols.KindMethod && token.EqualFold(text, f.name)
}

const sharedView = "another component renders this view, and its own member of that name is used there"

// use adds the place when it names the member in a component that renders the
// view, as resolve finds it in each.
func (f *finder) use(at blade.Span, u Use, resolve func(class string) *symbols.Symbol) {
	mine, others := false, false
	for _, class := range f.owners {
		switch sym := resolve(class.FQN); {
		case sym == nil:
		case f.member.is(sym):
			mine = true
		default:
			others = true
		}
	}
	if !mine {
		return
	}
	if others {
		u.Unsure = sharedView
	}
	f.add(at, u)
}

// expression adds the uses in an expression's paths. in is the component tags
// around it, for one Livewire reads names from Alpine first in.
func (f *finder) expression(refs []ref, alpine func(name string) string) {
	for _, r := range refs {
		for i, s := range r.segs {
			if !f.named(s.name) {
				continue
			}
			u := Use{}
			if i == 0 && r.kind == refMember {
				u.taken = livewiresOwn
				if !r.explicit && alpine != nil {
					if alpine(s.name) != "" {
						u.Unsure = alpine(s.name)
					}
					u.taken = func(name string) string {
						if notMembers[name] || keywords[name] && !(r.statement && len(r.segs) == 1) {
							return "`" + name + "` is a word of JavaScript"
						}
						if why := livewiresOwn(name); why != "" {
							return why
						}
						return alpine(name)
					}
				}
			}
			f.use(s.span, u, func(class string) *symbols.Symbol {
				t, ok := f.target(class, r, i)
				if !ok || t.Item {
					return nil
				}
				return t.Symbol
			})
		}
	}
}

// livewiresOwn says why a member can't be reached through `$wire` under a name
// that Livewire gives something of its own.
func livewiresOwn(name string) string {
	if magicNamed(name) == nil {
		return ""
	}
	return "`$wire." + name + "` is Livewire's own"
}

// markup reads the tags of the view, and its scripts.
func (f *finder) markup() {
	src := f.src
	d := diagnosis{Views: f.Views, src: src, nodes: f.nodes, scope: newAlpineScope(f.nodes)}
	type action struct {
		refs []ref
		in   *enclosing
	}
	var actions []action
	var in openTags
	m := markup{src: src, nodes: f.nodes,
		onTag: func(name blade.Span, event tagEvent, _ int) { in.tag(src[name.Start:name.End], event) },
		onRaw: func(content blade.Span) {
			if f.mentioned(content) {
				f.expression(readExpression(src, content, f.nodes, alpineLanguage).refs, nil)
			}
		},
	}
	m.read(len(src), func(a attribute) bool {
		f.parameter(a)
		if !a.hasValue || !a.closed {
			return true
		}
		d.scope.add(src, a, f.nodes)
		lang, ok := attributeLanguage(src, a)
		if !ok || !f.mentioned(a.value) {
			return true
		}
		refs := readExpression(src, a.value, f.nodes, lang).refs
		if lang == actionLanguage {
			// What Alpine defines is known once the whole view is read.
			actions = append(actions, action{refs, in.top})
			return true
		}
		f.expression(refs, nil)
		return true
	})
	for _, a := range actions {
		f.expression(a.refs, func(name string) string {
			if d.alpineDefines(name, a.in) {
				return "`" + name + "` may be the one Alpine defines around it"
			}
			return ""
		})
	}
}

// mentioned is a cheap test of whether a part of the view may name the member.
func (f *finder) mentioned(at blade.Span) bool {
	return f.member.Symbol.Kind == symbols.KindMethod || strings.Contains(f.src[at.Start:at.End], f.name) || f.member.MayUse(f.src[at.Start:at.End])
}

// parameter adds the attribute of a component's tag that gives the member.
func (f *finder) parameter(a attribute) {
	src := f.src
	text := src[a.name.Start:a.name.End]
	if tag := src[a.tag.Start:a.tag.End]; !strings.HasPrefix(tag, tagPrefix) || parameterOf(text) != f.name || !f.passable() {
		return
	}
	if a.tag != f.tag {
		p := place{src: src, nodes: f.nodes, attribute: a}
		f.tag, f.tagClass = a.tag, f.tagComponent(&p, p.tagAttributes())
	}
	if !f.takes(f.tagClass) {
		return
	}
	at := a.name
	if short, ok := strings.CutPrefix(text, ":$"); ok {
		// `:$count` is `:count="$count"`.
		at.Start += len(":")
		f.add(at, Use{write: func(name string) string { return attributeName(name) + `="$` + short + `"` }})
		return
	}
	at.Start += len(text) - len(strings.TrimPrefix(text, ":"))
	f.add(at, Use{write: attributeName})
}

// passable reports whether the member is something a tag can give.
func (f *finder) passable() bool {
	return f.member.Parameter != "" || f.member.Symbol.Kind == symbols.KindProperty
}

// takes reports whether what a tag of the class gives under the member's name
// is the member. What a parameter of mount() takes is that parameter's: a
// property of the same name is what mount() makes it.
func (f *finder) takes(class *symbols.Symbol) bool {
	if class == nil || !f.member.ownedBy(class) {
		return false
	}
	for _, p := range f.parameters(class.FQN) {
		if p.name == f.name {
			if f.member.Parameter != "" {
				return p.mount != nil && f.member.is(p.mount)
			}
			return p.mount == nil && f.member.is(p.property)
		}
	}
	return false
}

// directives adds the uses in what Blade's directives are given.
func (f *finder) directives() {
	for _, n := range f.nodes {
		if n.Kind != blade.KindDirective || !n.HasArgs || n.Name != "error" && n.Name != "entangle" && n.Name != "livewire" || !f.mentioned(n.Args) {
			continue
		}
		args, base := f.arguments(n)
		switch {
		case len(args) == 0:
		case n.Name != "livewire":
			f.path(args[0].Value, base)
		case len(args) > 1 && f.passable():
			f.given(args[0].Value, args[1].Value, base)
		}
	}
}

// arguments parses what a directive is given. The code read is the view's
// from base on.
func (f *finder) arguments(n blade.Node) (args []*ast.Arg, base phpText) {
	const open = "f("
	code := open + f.src[n.Args.Start:n.Args.End] + ");"
	base = phpText{src: code, at: n.Args.Start - len(open)}
	file := phpparser.ParseCode(code, token.Latest)
	if len(file.Stmts) == 1 {
		if s, ok := file.Stmts[0].(*ast.ExprStmt); ok {
			if call, ok := s.Expr.(*ast.Call); ok && call.Args != nil {
				return call.Args.Args, base
			}
		}
	}
	return nil, base
}

// phpText is PHP taken from a view, whose first byte is at an offset of it.
type phpText struct {
	src string
	at  int
}

// literal returns where in the view the text of a string is. ok is false for
// one that isn't plain text, or is written another way than it reads.
func (p phpText) literal(e ast.Expr) (at blade.Span, ok bool) {
	at, ok = plainString(e, p.src)
	return blade.Span{Start: at.Start + p.at, End: at.End + p.at}, ok
}

// plainString returns where the text of a string literal is, without quotes.
func plainString(e ast.Expr, src string) (at blade.Span, ok bool) {
	if e == nil {
		return at, false
	}
	text, ok := ast.StringValue(e, src)
	span := e.Bounds()
	at = blade.Span{Start: int(span.Start) + 1, End: int(span.End) - 1}
	return at, ok && at.Start <= at.End && src[at.Start:at.End] == text
}

// path adds the use in a string that is a property's path.
func (f *finder) path(e ast.Expr, base phpText) {
	if at, ok := base.literal(e); ok {
		f.expression([]ref{stringPath(f.src, at)}, nil)
	}
}

// stringPath reads the path a string of PHP holds: `items.*.name`.
func stringPath(src string, at blade.Span) ref {
	r := ref{kind: refPath, segs: readPath(src, at, nil)}
	for i := range r.segs {
		r.segs[i].unknown = r.segs[i].unknown || r.segs[i].name == "*"
	}
	return r
}

// given adds the keys `@livewire('counter', ['count' => 1])` gives the member
// under.
func (f *finder) given(component, data ast.Expr, base phpText) {
	array, ok := data.(*ast.Array)
	if !ok || f.Sources == nil {
		return
	}
	name, ok := ast.StringValue(component, base.src)
	if !ok {
		if name, ok = strings.CutSuffix(component.Bounds().Text(base.src), "::class"); !ok {
			return
		}
		name = `\` + strings.TrimPrefix(name, `\`)
	}
	class := f.component(f.Sources(), name)
	for _, it := range array.Items {
		if it == nil {
			continue
		}
		if at, ok := base.literal(it.Key); ok && parameterName(f.src[at.Start:at.End]) == f.name && f.takes(class) {
			u := Use{}
			if strings.Contains(f.src[at.Start:at.End], "-") {
				u.write = attributeName
			}
			f.add(at, u)
		}
	}
}
