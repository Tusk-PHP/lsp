package livewire

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Views answers what the `wire:` attributes and `$wire` of a component's
// view refer to: the component's public methods and properties, and what
// Livewire adds to them.
type Views struct {
	Index    *symbols.Index
	Resolver func() *resolve.Resolver
	// Read returns a file's source, open in the editor or on disk.
	Read func(uri string) string
	// Component returns the component a view belongs to, or "". only is set
	// when nothing else renders the view.
	Component func(uri string) (class string, only bool)
	// Renderers returns every component a view is rendered by.
	Renderers func(uri string) []*symbols.Symbol
	// Given returns the components whose property a variable of a view may be;
	// passed is set when other code gives the view one of that name.
	Given func(uri, name string) (components []*symbols.Symbol, passed bool)
	// Custom returns what the project registers with Blade, or nil.
	Custom func() *blade.Custom
	// Components finds the project's Blade components, or is nil.
	Components blade.Components
	// Sources returns where the project's Livewire components come from. Nil
	// leaves `<livewire:…>` and `@livewire` alone.
	Sources func() Sources
	// View returns the view a class component renders, or "". It may be nil.
	View func(class *symbols.Symbol) string
	// Events are the events the project names. It may be nil.
	Events *Events
}

func (v *Views) nodes(src string) []blade.Node {
	if v.Custom == nil {
		return blade.Parse(src)
	}
	return blade.ParseCustom(src, v.Custom())
}

// Item is something completion offers.
type Item struct {
	Label   string
	Insert  string
	Snippet bool
	Symbol  *symbols.Symbol // the method or property, if it is one
	Class   bool            // it names a component
	Event   bool            // it names an event
	Detail  string
	Doc     string
}

// Completions are the items that can replace Range.
type Completions struct {
	Range textpos.Range
	Items []Item
}

// Location is a place in a file.
type Location struct {
	URI   string
	Range textpos.Range
}

// Target is what a name in a view refers to.
type Target struct {
	Range textpos.Range
	// Symbol is the method or property; for an array's key, the property
	// that holds the array.
	Symbol *symbols.Symbol
	// Declared is where an array's key is, when it's written in the
	// property's default.
	Declared *Location
	// Item is set when the name is an array's key.
	Item bool
	// Doc describes a name that is Livewire's own.
	Doc string
}

// place is where a position is in the tags of a view.
type place struct {
	attribute
	src    string
	nodes  []blade.Node
	lines  blade.Lines
	offset int
	spot   spot
}

type spot int

const (
	onTagName spot = iota // of an opening or a closing tag
	onName                // of an attribute
	onValue               // of an attribute
	onNothing             // between the attributes of a component's tag
)

func (v *Views) openPlace(src string, pos textpos.Position) (place, bool) {
	p := place{src: src}
	if v == nil {
		return p, false
	}
	p.lines = blade.NewLines(src)
	p.offset = p.lines.Offset(pos.Line, pos.Character)
	if p.offset < 0 || p.offset > len(src) {
		return p, false
	}
	p.nodes = v.nodes(src)
	return p, true
}

func (v *Views) placeAt(src string, pos textpos.Position) (place, bool) {
	p, ok := v.openPlace(src, pos)
	return p, ok && p.locate()
}

// locate finds the tag and the attribute the offset is in. It reports false
// in PHP and outside the tags.
func (p *place) locate() bool {
	if blade.InPHP(p.nodes, p.offset) {
		return false
	}
	found := false
	var open blade.Span // the last tag opened
	m := markup{src: p.src, nodes: p.nodes, onTag: func(name blade.Span, event tagEvent, _ int) {
		if event == tagOpened {
			open = name
		}
		if event != tagEmpty && name.Start <= p.offset && p.offset <= name.End {
			p.attribute, p.spot, found = attribute{tag: name}, onTagName, true
		}
	}}
	m.read(p.offset, func(a attribute) bool {
		switch {
		case a.hasValue && a.value.Start <= p.offset && p.offset <= a.value.End:
			p.spot, found = onValue, true
		case a.name.Start <= p.offset && p.offset <= a.name.End:
			p.spot, found = onName, true
		}
		if found {
			p.attribute = a
		}
		return !found
	})
	if !found && p.offset > open.End && isSpace(p.src[p.offset-1]) && strings.HasPrefix(p.src[open.Start:open.End], tagPrefix) {
		rest := markupAt(p.src, p.nodes, open.Start)
		if end, _ := rest.tag(open.Start, len(p.src), func(attribute) bool { return true }); p.offset < end || end == len(p.src) && p.src[end-1] != '>' {
			p.attribute, p.spot, found = attribute{tag: open}, onNothing, true
		}
	}
	return found
}

func (p *place) nameText() string { return p.src[p.name.Start:p.name.End] }

func (p *place) language() (language, bool) { return attributeLanguage(p.src, p.attribute) }

func attributeLanguage(src string, a attribute) (language, bool) {
	tag, name := src[a.tag.Start:a.tag.End], src[a.name.Start:a.name.End]
	if tag == "flux:modal" && (name == "@close" || name == "@cancel") {
		return actionLanguage, true // Flux writes them as `wire:close` and `wire:cancel`
	}
	return languageOf(name, isComponentTag(tag), strings.HasPrefix(tag, tagPrefix))
}

func isComponentTag(tag string) bool {
	return strings.HasPrefix(tag, "x-") || strings.HasPrefix(tag, tagPrefix) || strings.HasPrefix(tag, "flux:")
}

func (p *place) rangeOf(s blade.Span) textpos.Range { return rangeIn(p.lines, s) }

// CompletionsAt completes at pos. ok is false where Livewire has nothing to
// say, and something else may answer.
func (v *Views) CompletionsAt(uri, src string, pos textpos.Position) (found Completions, ok bool) {
	p, ok := v.openPlace(src, pos)
	if !ok {
		return found, false
	}
	if name, ok := p.componentRef(true); ok {
		return v.completeComponent(&p, name)
	}
	if !p.locate() {
		return found, false
	}
	if name, ok := p.componentNameAt(); ok {
		return v.completeComponent(&p, name)
	}
	if p.spot != onValue {
		return v.completeName(&p)
	}
	lang, ok := p.language()
	if !ok {
		return found, false
	}
	if typed := src[p.value.Start:p.offset]; inBlade(typed) {
		return found, false
	}
	if found, ok := v.completeEvent(&p); ok {
		return found, true
	}
	class, _ := v.Component(uri)
	if class == "" {
		return found, false
	}
	items, span := v.completeValue(&p, class, lang)
	return Completions{Range: p.rangeOf(span), Items: items}, true
}

// inBlade reports whether an attribute's value ends in Blade that is still
// being typed: an echo, or a directive's name.
func inBlade(typed string) bool {
	if strings.LastIndex(typed, "{{") > strings.LastIndex(typed, "}}") || strings.LastIndex(typed, "{!!") > strings.LastIndex(typed, "!!}") {
		return true
	}
	word := len(typed)
	for word > 0 && parser.IsIdentByte(typed[word-1]) {
		word--
	}
	return word > 0 && typed[word-1] == '@'
}

// completeName offers the `wire:` attributes, and what a Livewire component's
// tag passes it.
func (v *Views) completeName(p *place) (found Completions, ok bool) {
	if p.spot == onTagName {
		return found, false
	}
	const prefix = "wire:"
	typed := p.src[p.name.Start:max(p.name.Start, p.offset)]
	if p.spot == onNothing {
		typed = ""
	}
	tag := p.src[p.tag.Start:p.tag.End]
	child := strings.HasPrefix(tag, tagPrefix)
	if child && !strings.HasPrefix(typed, prefix) {
		found, ok = v.completeParameter(p)
	}
	if !strings.HasPrefix(typed, prefix) &&
		(typed == "" || !strings.HasPrefix(prefix, typed) || isComponentTag(tag) && !child) ||
		v.Index.Lookup(Component) == nil {
		return found, ok
	}
	found.Range = p.rangeOf(p.name)
	if strings.Contains(typed, ".") {
		return found, true
	}
	for _, d := range directives {
		item := Item{Label: prefix + d.name, Insert: prefix + d.name, Doc: d.doc}
		if d.value != "" && !p.hasValue {
			item.Insert, item.Snippet = item.Insert+`="`+d.value+`"`, true
		}
		found.Items = append(found.Items, item)
	}
	return found, true
}

// completeEvent offers the events, or the components they're for, where an
// expression names one: `$dispatch('sa…')`.
func (v *Views) completeEvent(p *place) (Completions, bool) {
	typed, _ := tokens(p.src, blade.Span{Start: p.value.Start, End: p.offset}, p.nodes)
	names := eventNames(p.src, typed)
	if len(names) == 0 || !names[len(names)-1].open || v.Events == nil {
		return Completions{}, false
	}
	name := names[len(names)-1]
	for name.at.End < p.value.End && isEventByte(p.src[name.at.End]) {
		name.at.End++
	}
	if name.component {
		return v.completeComponent(p, name.at)
	}
	return Completions{Range: p.rangeOf(name.at), Items: v.EventItems()}, true
}

// completeValue offers what can be at the cursor in an attribute's value,
// read up to the cursor, and the text it replaces.
func (v *Views) completeValue(p *place, class string, lang language) ([]Item, blade.Span) {
	here := blade.Span{Start: p.offset, End: p.offset}
	e := readExpression(p.src, blade.Span{Start: p.value.Start, End: p.offset}, p.nodes, lang)
	offer := offer{views: v, class: class, lang: lang, quote: "'"}
	if p.value.Start > 0 && p.src[p.value.Start-1] == '\'' {
		offer.quote = `"`
	}
	if n := len(e.refs); n > 0 {
		r := e.refs[n-1]
		if last := r.segs[len(r.segs)-1]; last.span.End == p.offset && (len(e.toks) == 0 || e.toks[len(e.toks)-1].span.End == p.offset) {
			span := blade.Span{Start: last.span.Start, End: p.offset}
			for span.End < p.value.End && isNameByte(p.src[span.End]) {
				span.End++
			}
			offer.called = span.End < len(p.src) && p.src[span.End] == '('
			return offer.path(r), span
		}
	}
	if lang == alpineLanguage {
		return nil, here
	}
	for here.End < p.value.End && isNameByte(p.src[here.End]) {
		here.End++
	}
	offer.called = here.End < len(p.src) && p.src[here.End] == '('
	n := len(e.toks)
	switch {
	case n > 0 && e.toks[n-1].kind == tokName && e.toks[n-1].span.End == p.offset && e.punctAt(n-2) != '.':
		// The start of a name may be a word of JavaScript: `in|crement`.
		return offer.members(ref{statement: e.startsStatement(n - 1)}), blade.Span{Start: e.toks[n-1].span.Start, End: here.End}
	case !endsOperand(p.src, e.toks):
		return offer.members(ref{statement: e.startsStatement(n)}), here
	}
	return nil, here
}

// offer makes the items for a place in a component's view.
type offer struct {
	views  *Views
	class  string
	lang   language
	quote  string // what a string in the attribute's value is quoted with
	called bool   // an argument list follows already
}

func (o offer) path(r ref) []Item {
	switch {
	case r.kind == refMethod:
		return o.methods(func(m *symbols.Symbol) Item { return Item{Insert: m.Name} })
	case r.kind == refMember && len(r.segs) == 1:
		return o.members(r)
	case len(r.segs) == 1:
		return o.properties()
	}
	w := walker{views: o.views}
	val, ok := w.walk(o.class, r.segs[:len(r.segs)-1])
	if !ok {
		return nil
	}
	return w.children(val)
}

// members offers what a name of the component itself can be.
func (o offer) members(r ref) []Item {
	methods := o.methods(func(m *symbols.Symbol) Item {
		item := Item{Insert: m.Name}
		if o.lang != targetLanguage && !o.called && (r.explicit || len(m.Params) > 0) {
			item.call("", len(m.Params) > 0)
		}
		return item
	})
	switch {
	case o.lang == targetLanguage:
		return append(methods, o.properties()...)
	case r.explicit:
		items := append(methods, o.properties()...)
		items = append(items, o.magics(func(*magic) string { return "$" })...)
		return append(items, o.magics(func(m *magic) string {
			if m.alias {
				return ""
			}
			return "-"
		})...)
	case r.statement:
		items := append(methods, o.magics(func(m *magic) string {
			if m.action {
				return "$"
			}
			return "-"
		})...)
		return append(items, o.properties()...)
	}
	return append(o.properties(), methods...)
}

// call turns the name an item inserts into a call, with the cursor where
// its arguments go.
func (item *Item) call(quote string, arguments bool) {
	if !arguments {
		item.Insert += "()"
		return
	}
	item.Insert = strings.ReplaceAll(item.Insert, "$", `\$`) + "(" + quote + "$1" + quote + ")"
	item.Snippet = true
}

func (o offer) methods(item func(*symbols.Symbol) Item) []Item {
	var items []Item
	seen := map[string]bool{}
	for _, m := range o.views.Index.GetClassMembers(o.class) {
		if seen[m.Name] || !o.views.isAction(o.class, m) || isLifecycle(m) {
			continue
		}
		seen[m.Name] = true
		it := item(m)
		it.Label, it.Symbol = m.Name, m
		items = append(items, it)
	}
	return items
}

func (o offer) properties() []Item { return propertyItems(o.views.Index, o.class) }

func propertyItems(idx *symbols.Index, class string) []Item {
	var items []Item
	seen := map[string]bool{}
	for _, m := range idx.GetClassMembers(class) {
		if seen[m.Name] || !IsViewProperty(m) || strings.HasPrefix(m.ParentFQN, `Illuminate\`) {
			continue
		}
		seen[m.Name] = true
		name := strings.TrimPrefix(m.Name, "$")
		items = append(items, Item{Label: name, Insert: name, Symbol: m})
	}
	return items
}

// magics offers what Livewire adds, named with the prefix given: `$`, none,
// or `-` to leave one out.
func (o offer) magics(prefix func(*magic) string) []Item {
	var items []Item
	for i := range magics {
		m := &magics[i]
		with := prefix(m)
		if with == "-" {
			continue
		}
		name := with + m.name[1:]
		item := Item{Label: name, Insert: name, Detail: m.signature, Doc: m.doc}
		if strings.HasPrefix(m.signature, m.name+"(") && !o.called {
			arguments := !strings.HasSuffix(m.signature, "()")
			if quote := o.quote; arguments || o.lang == alpineLanguage {
				if m.argument == refMember && !strings.Contains(m.signature, "(event") {
					quote = ""
				}
				item.call(quote, arguments)
			}
		}
		items = append(items, item)
	}
	return items
}

// TargetAt returns what the name at pos refers to.
func (v *Views) TargetAt(uri, src string, pos textpos.Position) (Target, bool) {
	p, ok := v.openPlace(src, pos)
	if !ok {
		return Target{}, false
	}
	if name, ok := p.componentRef(false); ok {
		return v.componentTargetAt(&p, name)
	}
	if !p.locate() {
		return Target{}, false
	}
	if name, ok := p.componentNameAt(); ok {
		return v.componentTargetAt(&p, name)
	}
	if p.spot != onValue {
		name, ok := directiveOf(p.nameText())
		if !ok {
			return v.parameterTarget(&p)
		}
		doc, ok := directiveDoc(name)
		return Target{Range: p.rangeOf(p.name), Doc: doc}, ok
	}
	lang, ok := p.language()
	if !ok {
		return Target{}, false
	}
	class, _ := v.Component(uri)
	if class == "" {
		return Target{}, false
	}
	for _, r := range readExpression(src, p.value, p.nodes, lang).refs {
		for i, s := range r.segs {
			if s.span.Start > p.offset || p.offset > s.span.End || s.name == "" {
				continue
			}
			t, ok := v.target(class, r, i)
			t.Range = p.rangeOf(s.span)
			return t, ok
		}
	}
	return Target{}, false
}

// target finds what segment i of a path from the component refers to.
func (v *Views) target(class string, r ref, i int) (Target, bool) {
	name := r.segs[i].name
	if i == 0 && r.kind != refPath {
		// A name can be a method and a property at once: a call and an
		// action are the method.
		var prop *symbols.Symbol
		if !r.called && r.kind == refMember {
			prop = property(v.Index, class, name)
		}
		if m := v.action(class, name); m != nil && (prop == nil || r.statement && len(r.segs) == 1) {
			return Target{Symbol: m}, true
		}
		if prop != nil {
			return Target{Symbol: prop}, true
		}
		if m := magicNamed(name); m != nil && (r.explicit || strings.HasPrefix(name, "$")) {
			return Target{Doc: m.markdown()}, true
		}
		return Target{}, false
	}
	if r.called && i == len(r.segs)-1 {
		return Target{}, false // a method of a JavaScript value
	}
	w := walker{views: v}
	val, ok := w.walk(class, r.segs[:i+1])
	return Target{Symbol: val.symbol, Declared: val.declared, Item: val.item}, ok
}

// CallAt returns the component's method whose arguments pos is in, and
// which argument it is at.
func (v *Views) CallAt(uri, src string, pos textpos.Position) (method *symbols.Symbol, argument int, ok bool) {
	p, ok := v.placeAt(src, pos)
	if !ok || p.spot != onValue {
		return nil, 0, false
	}
	lang, ok := p.language()
	if !ok {
		return nil, 0, false
	}
	e := readExpression(src, blade.Span{Start: p.value.Start, End: p.offset}, p.nodes, lang)
	for i := len(e.open) - 1; i >= 0; i-- {
		b := e.open[i]
		if b.char != '(' {
			continue
		}
		if b.callee < 0 || len(e.refs[b.callee].segs) != 1 {
			return nil, 0, false
		}
		class, _ := v.Component(uri)
		m := v.action(class, e.refs[b.callee].segs[0].name)
		return m, b.commas, m != nil
	}
	return nil, 0, false
}

// isAction reports whether a view can call a member of a component: a
// public method, not static, that isn't the base component's.
func (v *Views) isAction(class string, m *symbols.Symbol) bool {
	return m.Kind == symbols.KindMethod && isPublic(m) && !m.IsStatic() && !v.inherited(Component, m)
}

// inherited reports whether m is a member a Livewire base class gives,
// itself or through its traits.
func (v *Views) inherited(base string, m *symbols.Symbol) bool {
	for _, b := range v.Index.ClassMembersNamed(base, m.Name) {
		if b.Kind == m.Kind && b.FQN == m.FQN {
			return true
		}
	}
	return false
}

// action returns the method a view calls by name, or nil.
func (v *Views) action(class, name string) *symbols.Symbol {
	for _, m := range v.Index.ClassMembersNamed(class, name) {
		if v.isAction(class, m) && !strings.HasPrefix(name, "$") {
			return m
		}
	}
	return nil
}

// property returns the public property of a class with this name, or nil.
func property(idx *symbols.Index, class, name string) *symbols.Symbol {
	if strings.HasPrefix(name, "$") {
		return nil
	}
	for _, m := range idx.ClassMembersNamed(class, name) {
		if m.Kind == symbols.KindProperty && isPublic(m) && !m.IsStatic() && !m.IsVirtual() {
			return m
		}
	}
	return nil
}

func isPublic(m *symbols.Symbol) bool {
	return m.Visibility == symbols.VisibilityPublic || m.Visibility == symbols.VisibilityNone
}

// isLifecycle reports whether a method is one Livewire or PHP calls itself:
// a view has no reason to.
func isLifecycle(m *symbols.Symbol) bool {
	switch m.Name {
	case "mount", "boot", "booted", "render", "rendering", "rendered", "exception", "placeholder":
		return true
	}
	if strings.HasPrefix(m.Name, "__") || strings.HasPrefix(m.Name, "_") && strings.HasPrefix(m.ParentFQN, `Livewire\`) {
		return true // `_startUpload()` and its kind are called by Livewire's JavaScript
	}
	if _, computed := computedName(m); computed {
		return true
	}
	for _, hook := range []string{"hydrate", "dehydrate", "updating", "updated", "queryString"} {
		if rest, ok := strings.CutPrefix(m.Name, hook); ok && (rest == "" || !('a' <= rest[0] && rest[0] <= 'z')) {
			return true
		}
	}
	return false
}

// identifier reports whether a segment is a name a class can declare.
func (s segment) identifier() bool { return !s.unknown && parser.IsIdentifier(s.name) }
