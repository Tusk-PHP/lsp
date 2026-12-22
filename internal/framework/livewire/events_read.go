package livewire

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const (
	onAttribute = `Livewire\Attributes\On`
	bladeSuffix = ".blade.php"
)

// readEvents reads the events a file names: in a view, those of its markup
// and of the PHP block it starts with.
func readEvents(uri, source string) []event {
	r := eventReader{uri: uri, src: source}
	if !strings.HasSuffix(uri, bladeSuffix) {
		r.php(source)
		return r.found
	}
	if block, ok := phpBlock(source); ok {
		r.php(block)
	}
	r.markup()
	return r.found
}

// eventReader reads the events of one file.
type eventReader struct {
	uri, src string
	found    []event

	// What follows is about the PHP being read.
	file *phpSource
	// classes are the classes around the node being read, innermost last.
	classes []openClass
	// sent is whom a dispatch is for, as the calls after it say.
	sent map[ast.Expr]recipient
}

type openClass struct {
	name string
	end  uint32
}

type recipient struct {
	self bool
	to   string
}

// phpEvents are the methods that dispatch an event, by the argument its name
// is in. `emit` and its kind are Livewire 2's.
var phpEvents = map[string]int{
	"dispatch": 0, "emit": 0, "emitSelf": 0, "emitUp": 0, "emitTo": 1, "dispatchBrowserEvent": 0,
}

// php reads the events a PHP file, or the PHP block of a view, names.
func (r *eventReader) php(source string) {
	if !strings.Contains(source, "->dispatch") && !strings.Contains(source, "->emit") && !strings.Contains(source, "isteners") &&
		!strings.Contains(source, "On(") && !strings.Contains(source, voltNamespace) {
		return // most files name no event, and are never parsed for one
	}
	r.file = parsePHP(source)
	r.sent = map[ast.Expr]recipient{}
	ast.Walk(r.file.tree, func(n ast.Node) bool {
		at := n.Bounds().Start
		for len(r.classes) > 0 && at >= r.classes[len(r.classes)-1].end {
			r.classes = r.classes[:len(r.classes)-1]
		}
		switch n := n.(type) {
		case *ast.ClassDecl:
			r.enter(n.Name, n.Bounds())
			r.listening(n.Attrs, "$refresh")
		case *ast.TraitDecl:
			r.enter(n.Name, n.Bounds())
		case *ast.Method:
			r.method(n)
		case *ast.PropertyItem:
			if n.Var != nil && n.Var.Text(source) == "$listeners" && len(r.classes) > 0 {
				r.listeners(n.Default)
			}
		case *ast.MethodCall:
			r.call(n)
		case *ast.Call:
			if name, ok := r.file.voltFunction(n); ok && name == "on" && len(r.classes) == 0 {
				r.voltListeners(n)
			}
		}
		return true
	})
}

// IsEventArg reports whether an argument in PHP names an event a component
// dispatches: `$this->dispatch('saved')`. classesOf returns the classes an
// expression may be of.
func IsEventArg(idx *symbols.Index, arg ast.CallArg, classesOf func(ast.Expr) []string) bool {
	at, ok := phpEvents[arg.Method]
	if !ok || arg.Static || arg.InArray || arg.Value != ast.ArgString || arg.Name != "event" && (arg.Name != "" || arg.Index != at) {
		return false
	}
	return slices.ContainsFunc(classesOf(arg.Receiver), func(class string) bool {
		sym := idx.Lookup(class)
		if sym == nil {
			// The class of a single-file component goes by another name in the
			// PHP made of its view.
			return parser.IsAnonymousClass(class)
		}
		return sym.Kind == symbols.KindTrait || IsComponent(idx, class)
	})
}

// IsListenerArg reports whether an attribute's argument names an event:
// `#[On('saved')]` or `#[On(['saved'])]`. resolveClass resolves a class's
// name as the file writes it.
func IsListenerArg(arg ast.CallArg, resolveClass func(string) string) bool {
	return arg.Attribute && arg.Value == ast.ArgString && token.EqualFold(resolveClass(arg.Class), onAttribute)
}

func (r *eventReader) enter(name *ast.Identifier, span ast.Span) {
	class := parser.AnonymousClassName + "@"
	if name != nil || len(r.classes) == 0 {
		// One inside another's method is no component.
		class = r.file.declared(name, span)
	}
	r.classes = append(r.classes, openClass{name: class, end: span.End})
}

func (r *eventReader) class() string {
	if len(r.classes) == 0 {
		return ""
	}
	return r.classes[len(r.classes)-1].name
}

// add records the event a string names, unless it is only known at runtime.
func (r *eventReader) add(name ast.Expr, e event) {
	text, ok := ast.StringValue(name, r.src)
	if !ok || !isEventName(text) {
		return
	}
	span := name.Bounds()
	e.name = text
	e.at.URI = r.uri
	e.at.Range.Start.Line, e.at.Range.Start.Character = r.file.lines.Position(span.Start + 1)
	e.at.Range.End.Line, e.at.Range.End.Character = r.file.lines.Position(span.End - 1)
	r.found = append(r.found, e)
}

// listening reads `#[On('saved')]` and `#[On(['saved', 'deleted'])]`.
func (r *eventReader) listening(groups []*ast.AttributeGroup, method string) {
	for _, g := range groups {
		for _, a := range g.Attrs {
			if a.Name == nil || a.Args == nil || !token.EqualFold(r.file.className(a.Name.Text(r.src)), onAttribute) {
				continue
			}
			listener := event{listens: true, class: r.class(), method: method}
			arg := argument(r.src, a.Args, 0, "event")
			if names, ok := arg.(*ast.Array); ok {
				for _, it := range names.Items {
					if it != nil {
						r.add(it.Value, listener)
					}
				}
				continue
			}
			r.add(arg, listener)
		}
	}
}

func (r *eventReader) method(m *ast.Method) {
	if m.Name == nil {
		return
	}
	name := m.Name.Text(r.src)
	r.listening(m.Attrs, name)
	if !token.EqualFold(name, "getListeners") || m.Body == nil {
		return
	}
	for _, stmt := range m.Body.Stmts {
		if ret, ok := stmt.(*ast.Return); ok {
			r.listeners(ret.Value)
			if merge, ok := ret.Value.(*ast.Call); ok && merge.Args != nil {
				for _, a := range merge.Args.Args {
					r.listeners(a.Value)
				}
			}
		}
	}
}

// listeners reads an array of listeners: `['saved' => 'refresh', 'deleted']`,
// where a method of the event's own name hears the last.
func (r *eventReader) listeners(e ast.Expr) {
	array, ok := e.(*ast.Array)
	if !ok {
		return
	}
	for _, it := range array.Items {
		if it == nil {
			continue
		}
		method, _ := ast.StringValue(it.Value, r.src)
		name := it.Key
		if name == nil {
			name = it.Value
		}
		r.add(name, event{listens: true, class: r.class(), method: method})
	}
}

// voltListeners reads a functional Volt component's `on(['saved' => …])`.
func (r *eventReader) voltListeners(call *ast.Call) {
	if call.Args == nil {
		return
	}
	for _, a := range call.Args.Args {
		value := a.Value
		if fn, ok := value.(*ast.ArrowFunction); ok {
			value = fn.Body
		}
		r.listeners(value)
	}
}

func (r *eventReader) call(call *ast.MethodCall) {
	name := ast.MethodName(r.src, call)
	switch name {
	case "to", "self", "component":
		// `$this->dispatch('saved')->to(Counter::class)`: the call around is
		// read before the one it's made on.
		to := r.sent[call]
		if name == "self" {
			to.self = true
		} else {
			to = r.recipient(call.Args, to, 0)
		}
		r.sent[call.Object] = to
		return
	}
	at, ok := phpEvents[name]
	if !ok || call.Args == nil || !r.isComponent(call.Object) {
		return
	}
	e := event{class: r.class()}
	if _, own := call.Object.(*ast.Variable); own && call.Object.Bounds().Text(r.src) != "$this" {
		e.class = "" // `$livewire`, in the schema of a component
	}
	to := r.recipient(call.Args, r.sent[call], -1)
	if name == "emitTo" {
		to = r.recipient(call.Args, to, 0)
	}
	e.self, e.to = to.self || name == "emitSelf", to.to
	r.add(argument(r.src, call.Args, at, "event"), e)
}

// isComponent reports whether an expression may be a component: `$this`, or
// what Filament calls `$livewire`.
func (r *eventReader) isComponent(e ast.Expr) bool {
	v, ok := e.(*ast.Variable)
	if !ok {
		return false
	}
	name := v.Text(r.src)
	return name == "$this" || name == "$livewire"
}

// recipient reads who an event is for from a call's arguments: the
// component in the one at a position, or in `to:` and `self:`.
func (r *eventReader) recipient(args *ast.ArgList, to recipient, position int) recipient {
	for _, name := range []string{"component", "to"} {
		switch e := argument(r.src, args, position, name).(type) {
		case *ast.Literal:
			if text, ok := ast.StringValue(e, r.src); ok {
				to.to = text
			}
		case *ast.ClassConstFetch:
			if class := r.file.classConst(e); class != "" {
				to.to = `\` + class
			}
		}
	}
	if self := argument(r.src, args, -1, "self"); self != nil && token.EqualFold(self.Bounds().Text(r.src), "true") {
		to.self = true
	}
	return to
}

// argument returns the argument at a position, or given by name.
func argument(src string, args *ast.ArgList, position int, name string) ast.Expr {
	if args == nil {
		return nil
	}
	for i, a := range args.Args {
		if a.Name != nil && a.Name.Text(src) == name || a.Name == nil && !a.Unpack && i == position {
			return a.Value
		}
	}
	return nil
}

// markup reads the events the tags of a view dispatch and listen for.
func (r *eventReader) markup() {
	src := r.src
	if !strings.Contains(src, "ispatch") && !strings.Contains(src, "$emit") && !strings.Contains(src, "on(") && !mayListen(src) {
		return // most views name no event, and are never parsed for one
	}
	nodes := blade.Parse(src)
	lines := blade.NewLines(src)
	add := func(at blade.Span, e event) {
		e.name = src[at.Start:at.End]
		e.at.URI = r.uri
		e.at.Range = rangeIn(lines, at)
		r.found = append(r.found, e)
	}
	attributes(src, nodes, len(src), func(a attribute) bool {
		if !a.hasValue || !a.closed {
			return true
		}
		if name, at, ok := heardBy(src, a.name); ok {
			add(at, event{listens: true, attribute: true})
			// `.camel` and `.dot` write a name an attribute can't.
			r.found[len(r.found)-1].name = name
		}
		if value := src[a.value.Start:a.value.End]; strings.Contains(value, "ispatch") || strings.Contains(value, "mit") || strings.Contains(value, "on(") {
			toks, _ := tokens(src, a.value, nodes)
			for _, n := range eventNames(src, toks) {
				if text := src[n.at.Start:n.at.End]; !n.open && !n.component && isEventName(text) {
					add(n.at, event{listens: n.listens, self: n.self, to: n.to})
				}
			}
		}
		return true
	})
}

// mayListen is a cheap test of whether a view has an attribute that listens
// for an event.
func mayListen(src string) bool {
	for _, prefix := range listening {
		for i := 0; ; {
			k := strings.Index(src[i:], prefix)
			if k < 0 {
				break
			}
			name := blade.Span{Start: i + k, End: i + k + len(prefix)}
			for name.End < len(src) && strings.IndexByte(" \t\r\n\f=>/\"'<(", src[name.End]) < 0 {
				name.End++
			}
			i = name.End
			if _, _, ok := heardBy(src, name); ok && strings.HasPrefix(strings.TrimLeft(src[i:min(i+maxGap, len(src))], " \t\r\n\f"), "=") {
				return true
			}
		}
	}
	return false
}

// maxGap bounds the space looked past between an attribute's name and its `=`.
const maxGap = 64

// listening are what an attribute that listens for an event starts with.
var listening = []string{"@", "x-on:", "wire:"}

// heardBy returns the event an attribute listens for: `@saved.window`,
// `x-on:saved` or `wire:saved`. ok is false for those of the browser that a
// view is full of, and for Livewire's own directives.
func heardBy(src string, attr blade.Span) (name string, at blade.Span, ok bool) {
	text := src[attr.Start:attr.End]
	prefix := ""
	for _, p := range listening {
		if strings.HasPrefix(text, p) {
			prefix = p
		}
	}
	name, modifiers, _ := strings.Cut(text[len(prefix):], ".")
	if prefix == "" || events[name] || !isEventName(name) || prefix == "wire:" && (strings.Contains(name, ":") || isDirective(name)) {
		return "", at, false
	}
	at = blade.Span{Start: attr.Start + len(prefix), End: attr.Start + len(prefix) + len(name)}
	for m := range strings.SplitSeq(modifiers, ".") {
		switch m {
		case "camel":
			name = parameterName(name)
		case "dot":
			name = strings.ReplaceAll(name, "-", ".")
		}
	}
	return name, at, true
}

func isDirective(name string) bool {
	if plainDirectives[name] {
		return true
	}
	for _, d := range directives {
		if d.name == name {
			return true
		}
	}
	return false
}

// jsEvents are the functions of JavaScript that name an event.
var jsEvents = map[string]struct {
	listens, self bool
	to            bool // the component comes first, then the event
}{
	"dispatch": {}, "dispatchSelf": {self: true}, "dispatchTo": {to: true},
	"emit": {}, "emitUp": {}, "emitSelf": {self: true}, "emitTo": {to: true},
	"on": {listens: true},
}

// eventName is a string given to one of jsEvents.
type eventName struct {
	at            blade.Span
	open          bool // still being typed
	component     bool // it names the component the event is for
	listens, self bool
	to            string
}

// eventNames returns the strings that name events in an expression, and the
// components they're for.
func eventNames(src string, toks []jsToken) []eventName {
	var found []eventName
	text := func(i int) string { return src[toks[i].span.Start:toks[i].span.End] }
	// next adds the string at i, the whole of an argument.
	next := func(i int, n eventName) bool {
		if i >= len(toks) || toks[i].kind != tokString || i+1 < len(toks) && toks[i+1].punct != ',' && toks[i+1].punct != ')' {
			return false
		}
		n.at, n.open = toks[i].span, toks[i].open
		found = append(found, n)
		return true
	}
	for i := 0; i+1 < len(toks); i++ {
		if toks[i].kind != tokName || toks[i+1].punct != '(' {
			continue
		}
		name, magic := strings.CutPrefix(text(i), "$")
		fn, ok := jsEvents[name]
		// Without the `$` it is a method of Livewire's, and `$on` always is.
		onLivewire := i > 1 && toks[i-1].punct == '.' && (text(i-2) == "$wire" || text(i-2) == "Livewire" || text(i-2) == "$parent")
		if !ok || !onLivewire && (!magic || fn.listens) {
			continue
		}
		n := eventName{listens: fn.listens, self: fn.self}
		at := i + 2
		if fn.to {
			if !next(at, eventName{component: true}) {
				continue
			}
			n.to = text(at)
			at += 2
		}
		next(at, n)
	}
	return found
}

func rangeIn(lines blade.Lines, s blade.Span) (r textpos.Range) {
	r.Start.Line, r.Start.Character = lines.Position(s.Start)
	r.End.Line, r.End.Character = lines.Position(s.End)
	return r
}
