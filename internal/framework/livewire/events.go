package livewire

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Components talk to each other through events: one dispatches a name, and
// whatever listens for that name hears it. Events indexes the places that
// write a name, per file as files are indexed, so a request looks a name up
// and never scans.

// event is one place that names an event.
type event struct {
	name    string
	at      Location // of the name, without its quotes
	listens bool
	// class is the class the place is in, "" in a view's markup.
	class string
	// method is the method a listener calls, if it says.
	method string
	// attribute is set for a listener written as an attribute, as Alpine's
	// `@saved`: it may be for an event of the browser.
	attribute bool
	// self and to are who a dispatch is for, when not everyone: the
	// component itself, or one by its class or its name.
	self bool
	to   string
}

// Events indexes the events the project's code names, and those the
// components of its packages listen for.
type Events struct {
	mu     sync.RWMutex
	files  map[string][]event // file → the events it names
	byName map[string][]event
	// vendor are the files AddVendorListeners read.
	vendor []string
}

// NewEvents returns an empty index.
func NewEvents() *Events {
	return &Events{files: map[string][]event{}, byName: map[string][]event{}}
}

// IndexFile reads the events a PHP file or a Blade view names, replacing what
// was read from it before; an empty source removes it.
func (x *Events) IndexFile(uri, source string) {
	if x == nil {
		return
	}
	found := readEvents(uri, source)
	x.mu.Lock()
	defer x.mu.Unlock()
	x.replaceLocked(uri, found)
}

func (x *Events) replaceLocked(uri string, found []event) {
	old := x.files[uri]
	if len(old) == 0 && len(found) == 0 || reflect.DeepEqual(old, found) {
		return
	}
	for _, e := range old {
		kept := slices.DeleteFunc(x.byName[e.name], func(o event) bool { return o.at.URI == uri })
		if len(kept) == 0 {
			delete(x.byName, e.name)
		} else {
			x.byName[e.name] = kept
		}
	}
	if len(found) == 0 {
		delete(x.files, uri)
		return
	}
	x.files[uri] = found
	for _, e := range found {
		x.byName[e.name] = append(x.byName[e.name], e)
	}
}

// AddVendorListeners reads the `#[On]` methods the app's components get from
// packages, whose files aren't read otherwise. It runs once everything is
// indexed, and again when the packages change.
func (x *Events) AddVendorListeners(idx *symbols.Index) {
	if x == nil || idx == nil {
		return
	}
	found := map[string][]event{}
	seen := map[string]bool{}
	var read func(class *symbols.Symbol)
	read = func(class *symbols.Symbol) {
		if class == nil || seen[class.FQN] {
			return
		}
		seen[class.FQN] = true
		for _, trait := range idx.TraitsOf(class.FQN) {
			read(idx.Lookup(trait))
		}
		if !idx.IsVendorFile(class.URI) {
			return
		}
		for _, m := range class.Children {
			for _, a := range m.Attributes() {
				value, _ := a.Args.Get("event", 0)
				name, ok := parser.StringLiteral(value)
				if m.Kind == symbols.KindMethod && a.FQN == onAttribute && ok && isEventName(name) {
					found[m.URI] = append(found[m.URI], event{name: name, at: Location{URI: m.URI, Range: m.Range}, listens: true, class: class.FQN, method: m.Name})
				}
			}
		}
	}
	for _, class := range idx.GetDescendants(Component) {
		read(class)
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, uri := range x.vendor {
		x.replaceLocked(uri, nil)
	}
	x.vendor = x.vendor[:0]
	for uri, events := range found {
		x.replaceLocked(uri, events)
		x.vendor = append(x.vendor, uri)
	}
}

// named returns the places that name an event, by file and place.
func (x *Events) named(name string) []event {
	if x == nil {
		return nil
	}
	x.mu.RLock()
	out := slices.Clone(x.byName[name])
	x.mu.RUnlock()
	slices.SortStableFunc(out, func(a, b event) int {
		return cmp.Or(cmp.Compare(a.at.URI, b.at.URI), cmp.Compare(a.at.Range.Start.Line, b.at.Range.Start.Line), cmp.Compare(a.at.Range.Start.Character, b.at.Range.Start.Character))
	})
	return out
}

// names returns every name indexed, sorted.
func (x *Events) names() []string {
	if x == nil {
		return nil
	}
	x.mu.RLock()
	out := make([]string, 0, len(x.byName))
	for name := range x.byName {
		out = append(out, name)
	}
	x.mu.RUnlock()
	slices.Sort(out)
	return out
}

// isEventName reports whether text is an event's name as it will be when the
// code runs: nothing in it is filled in then, as `post.{id}` or `{{ $name }}`
// are, and it isn't a broadcast Laravel Echo listens for (`echo:orders,Paid`).
func isEventName(text string) bool {
	for i := 0; i < len(text); i++ {
		if !isEventByte(text[i]) {
			return false
		}
	}
	return text != "" && !(strings.HasPrefix(text, "echo") && strings.Contains(text, ":"))
}

func isEventByte(c byte) bool {
	return parser.IsIdentByte(c) || c == '-' || c == '.' || c == ':' || c == '/'
}

// EventTarget is an event named at a position.
type EventTarget struct {
	Name  string
	Range textpos.Range
	// Definitions are the other side of it: the listeners a dispatch
	// reaches, or the dispatches a listener hears.
	Definitions []Location
	// Listeners and Dispatches are every place that names it.
	Listeners, Dispatches []Location
	Doc                   string
}

// EventAt returns the event a file names at pos: in the PHP of a component,
// or in the markup of a view.
func (v *Views) EventAt(uri, src string, pos textpos.Position) (EventTarget, bool) {
	if v == nil || v.Events == nil || !onEventName(src, pos) {
		return EventTarget{}, false
	}
	found := readEvents(uri, src)
	i := slices.IndexFunc(found, func(e event) bool {
		r := e.at.Range
		return r.Start.Line == pos.Line && r.Start.Character <= pos.Character && pos.Character <= r.End.Character
	})
	if i < 0 || !v.fromComponent(found[i]) {
		return EventTarget{}, false
	}
	here := found[i]
	all := slices.DeleteFunc(v.Events.named(here.name), func(e event) bool { return !v.fromComponent(e) })
	if here.attribute && !slices.ContainsFunc(all, func(e event) bool { return !e.attribute }) {
		return EventTarget{}, false // the browser's own, as far as anyone knows
	}
	t := EventTarget{Name: here.name, Range: here.at.Range}
	for _, e := range all {
		if e.listens {
			t.Listeners = append(t.Listeners, e.at)
		} else {
			t.Dispatches = append(t.Dispatches, e.at)
		}
		if e.listens != here.listens && (here.listens && v.reaches(e, here) || e.listens && v.reaches(here, e)) {
			t.Definitions = append(t.Definitions, e.at)
		}
	}
	t.Doc = v.describeEvent(here.name, all)
	return t, true
}

// onEventName is a cheap test of whether pos may be on an event's name: in a
// word that a quote, or what starts a listening attribute, comes before.
func onEventName(src string, pos textpos.Position) bool {
	at := blade.NewLines(src).Offset(pos.Line, pos.Character)
	if at < 0 || at > len(src) {
		return false
	}
	start := at
	for start > 0 && isEventByte(src[start-1]) {
		start--
	}
	return start > 0 && strings.IndexByte(`'"@`, src[start-1]) >= 0 ||
		strings.HasPrefix(src[start:], "x-on:") || strings.HasPrefix(src[start:], "wire:")
}

// fromComponent reports whether a place is a component's. `$this` in a trait
// may be one, and so may a class that isn't indexed.
func (v *Views) fromComponent(e event) bool {
	if e.class == "" {
		return true
	}
	class := v.Index.Lookup(e.class)
	return class == nil || class.Kind == symbols.KindTrait || IsComponent(v.Index, e.class)
}

// owner is the component a place is in, or "".
func (v *Views) owner(e event) string {
	if e.class == "" && !e.attribute {
		class, _ := v.Component(e.at.URI)
		return class
	}
	return e.class
}

// reaches reports whether a listener hears a dispatch.
func (v *Views) reaches(dispatch, listener event) bool {
	target := ""
	switch {
	case dispatch.self:
		target = v.owner(dispatch)
	case strings.Contains(dispatch.to, `\`):
		target = strings.TrimPrefix(dispatch.to, `\`)
	case dispatch.to != "" && v.Sources != nil:
		if class := v.component(v.Sources(), dispatch.to); class != nil {
			target = class.FQN
		}
	default:
		return true
	}
	if target == "" {
		return true // no telling whom it's for
	}
	owner := v.owner(listener)
	return owner != "" && v.Index.IsSubtypeOf(target, owner)
}

// maxDescribed bounds how many places a hover lists.
const maxDescribed = 5

func (v *Views) describeEvent(name string, all []event) string {
	var doc strings.Builder
	doc.WriteString("Livewire event `" + name + "`")
	list := func(title string, listens bool) {
		var places []string
		for _, e := range all {
			if e.listens == listens {
				if place := e.place(); !slices.Contains(places, place) {
					places = append(places, place)
				}
			}
		}
		if len(places) == 0 {
			return
		}
		doc.WriteString("\n\n" + title + ":\n")
		for i, place := range places {
			if i == maxDescribed {
				doc.WriteString("\n- and more")
				break
			}
			doc.WriteString("\n- `" + place + "`")
		}
	}
	list("Heard by", true)
	list("Dispatched from", false)
	return doc.String()
}

// place tells the user where an event is named.
func (e event) place() string {
	switch {
	case e.class == "" || parser.IsAnonymousClass(e.class):
		return blade.ViewPath(e.at.URI)
	case e.method != "" && e.method != "$refresh":
		return e.class + "::" + e.method + "()"
	}
	return e.class
}

// EventItems offers the events a component can dispatch or listen for: those
// one does already. A name only markup listens for may be the browser's.
func (v *Views) EventItems() []Item {
	if v == nil {
		return nil
	}
	var items []Item
	for _, name := range v.Events.names() {
		for _, e := range v.Events.named(name) {
			if !e.attribute && v.fromComponent(e) {
				items = append(items, Item{Label: name, Insert: name, Event: true, Detail: e.place()})
				break
			}
		}
	}
	return items
}
