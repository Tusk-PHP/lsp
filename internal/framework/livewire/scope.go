package livewire

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
)

// An action's names are read from Alpine first: Livewire leaves alone each
// one an `x-data` or `x-for` defines on the element or around it, up to the
// component's root. Those can be in the view, or in the template of a Blade
// component the element is in, or is.

// alpineScope is the names some markup gives Alpine expressions.
type alpineScope struct {
	names   map[string]bool
	unknown bool // some come from code that can't be read
}

func newAlpineScope(nodes []blade.Node) *alpineScope {
	s := &alpineScope{names: map[string]bool{}}
	for _, n := range nodes {
		// `@component('modal')` puts what follows in another template.
		s.unknown = s.unknown || n.Kind == blade.KindDirective && strings.HasPrefix(n.Name, "component")
	}
	return s
}

// add reads the names an attribute defines. It reports false for one that
// can't define any.
func (s *alpineScope) add(src string, a attribute, nodes []blade.Node) bool {
	name := src[a.name.Start:a.name.End]
	switch name {
	case "x-data", "x-for":
	case "x-bind":
		s.unknown = true // an object of attributes, x-data maybe among them
		return true
	default:
		return false
	}
	toks, whole := tokens(src, a.value, nodes)
	if !whole || name == "x-data" && len(toks) > 0 && toks[0].punct != '{' {
		s.unknown = true
		return true
	}
	for i, t := range toks {
		text := src[t.span.Start:t.span.End]
		switch t.kind {
		case tokName, tokString:
			s.names[text] = true
		case tokValue:
			// What Blade renders may be a key.
			if c := src[t.span.Start]; i > 0 && (toks[i-1].punct == '{' || toks[i-1].punct == ',') && (c == '{' || c == '@' || c == '<') {
				s.unknown = true
			}
		case tokPunct:
			s.unknown = s.unknown || text == "..."
		}
	}
	return true
}

// enclosing is a Blade component's tag, and those it is in.
type enclosing struct {
	tag    string
	parent *enclosing
	depth  int
}

// maxEnclosing bounds how many components around an element are looked at.
const maxEnclosing = 32

// openTags follows which component tags are open.
type openTags struct {
	top  *enclosing
	open map[string]int
}

func (c *openTags) tag(name string, event tagEvent) {
	if !wraps(name) {
		return
	}
	switch event {
	case tagOpened:
		depth := 1
		if c.top != nil {
			depth = c.top.depth + 1
		}
		if c.open == nil {
			c.open = map[string]int{}
		}
		c.open[name]++
		c.top = &enclosing{tag: name, parent: c.top, depth: depth}
	default:
		// A tag left open inside this one ends with it.
		for closed := false; !closed && c.open[name] > 0; {
			closed = c.top.tag == name
			c.open[c.top.tag]--
			c.top = c.top.parent
		}
	}
}

// wraps reports whether a tag is rendered by a template of its own. A slot's
// is its component's.
func wraps(tag string) bool {
	return isComponentTag(tag) && tag != "x-slot" && !strings.HasPrefix(tag, "x-slot:") ||
		!strings.HasPrefix(tag, "x-") && strings.Contains(tag, ":")
}

// fromAlpine reports whether a name may be one Alpine gives an element in
// these components.
func (d *diagnosis) fromAlpine(name string, in *enclosing) bool {
	if d.scope.names[name] || in != nil && in.depth > maxEnclosing {
		return true
	}
	for ; in != nil; in = in.parent {
		if s := d.template(in.tag); s.unknown || s.names[name] {
			return true
		}
	}
	return false
}

// template returns the scope a component's template gives what is in it.
func (d *diagnosis) template(tag string) *alpineScope {
	if s, ok := d.templates[tag]; ok {
		return s
	}
	s := &alpineScope{names: map[string]bool{}}
	d.readTemplate(s, tag, map[string]bool{})
	if d.templates == nil {
		d.templates = map[string]*alpineScope{}
	}
	d.templates[tag] = s
	return s
}

// readTemplate adds to s what a component's template defines, and the
// templates of the components in it that may hold its slot. Only an
// anonymous component's template is surely the one its name gives.
func (d *diagnosis) readTemplate(s *alpineScope, tag string, seen map[string]bool) {
	if s.unknown || seen[tag] {
		return
	}
	seen[tag] = true
	name, ok := strings.CutPrefix(tag, "x-")
	if !ok {
		if name, ok = strings.CutPrefix(tag, "flux:"); ok {
			name = "flux::" + name
		}
	}
	var src string
	if ok && d.Components != nil {
		if comp, found := d.Components.Component(name); found && comp.ClassFQN == "" {
			src = d.Read(comp.ViewURI)
		}
	}
	if src == "" {
		s.unknown = true
		return
	}
	nodes := d.Views.nodes(src)
	s.unknown = newAlpineScope(nodes).unknown
	read := 0
	var inside []string
	m := markup{src: src, nodes: nodes, onTag: func(name blade.Span, event tagEvent, at int) {
		switch tag := src[name.Start:name.End]; {
		case !wraps(tag):
		case event == tagOpened:
			inside = append(inside, tag)
		case event == tagEmpty && !strings.Contains(src[name.End:at], "$attributes"):
			// With nothing inside and no attributes passed on, it can't
			// hold the element.
			inside = inside[:len(inside)-1]
		}
	}}
	m.read(len(src), func(a attribute) bool {
		if src[a.name.Start:a.name.End] == "x-data" {
			read++
		}
		s.add(src, a, nodes)
		return true
	})
	// PHP may write one too: `$attributes->merge(['x-data' => …])`.
	s.unknown = s.unknown || mentions(src, "x-data") > read
	for _, tag := range inside {
		d.readTemplate(s, tag, seen)
	}
}

// mentions counts word in a template, leaving out Blade's comments.
func mentions(src, word string) int {
	n := 0
	for {
		text, rest, comment := strings.Cut(src, blade.CommentOpen)
		n += strings.Count(text, word)
		if !comment {
			return n
		}
		src = rest[after(rest, blade.CommentClose, 0):]
	}
}
