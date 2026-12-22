package livewire

import (
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
)

// attribute is an attribute of a tag in a Blade view, as the browser gets
// it: `wire:click="save"`. What Blade renders inside it stays in the value.
type attribute struct {
	tag, name blade.Span
	value     blade.Span // without its quotes
	hasValue  bool
	closed    bool // the value's quote is closed, or it needs none
}

// markup reads the tags of a view, in one pass. Blade's comments, PHP and
// directives are skipped wherever they are, so the quotes and brackets in
// them don't end a value or a tag.
type markup struct {
	src   string
	nodes []blade.Node // sorted by where they start
	next  int
	// onTag is called with a tag's name when it opens and when it closes, and
	// how far the tag is read. It may be nil.
	onTag func(name blade.Span, event tagEvent, at int)
	// onRaw is called with what a script or a style holds. It may be nil.
	onRaw func(content blade.Span)
}

type tagEvent int

const (
	tagOpened tagEvent = iota
	tagClosed          // `</name>`
	tagEmpty           // the `/>` of the tag just opened, which has nothing inside
)

// markupAt reads from offset at on.
func markupAt(src string, nodes []blade.Node, at int) markup {
	return markup{src: src, nodes: nodes, next: sort.Search(len(nodes), func(i int) bool { return nodes[i].Span.Start >= at })}
}

// attributes calls visit for each attribute that starts at or before limit,
// in order, until it returns false.
func attributes(src string, nodes []blade.Node, limit int, visit func(attribute) bool) {
	m := markup{src: src, nodes: nodes}
	m.read(limit, visit)
}

func (m *markup) read(limit int, visit func(attribute) bool) {
	src := m.src
	for i := 0; i <= limit && i < len(src); {
		if end, ok := m.skip(i); ok {
			i = end
			continue
		}
		if src[i] != '<' {
			i++
			continue
		}
		switch rest := src[i:]; {
		case strings.HasPrefix(rest, "<!--"):
			i = after(src, "-->", i+len("<!--"))
		case len(rest) > 1 && isLetter(rest[1]):
			var ok bool
			if i, ok = m.tag(i+1, limit, visit); !ok {
				return
			}
		case len(rest) > 2 && rest[1] == '/' && isLetter(rest[2]):
			i += len("</")
			name := tagName(src, i)
			m.event(name, tagClosed, name.End)
			i = name.End
		default:
			i++
		}
	}
}

// skip returns the end of the Blade at i, if any starts there.
func (m *markup) skip(i int) (int, bool) {
	if strings.HasPrefix(m.src[i:], blade.CommentOpen) {
		return after(m.src, blade.CommentClose, i+len(blade.CommentOpen)), true
	}
	for m.next < len(m.nodes) && m.nodes[m.next].Span.Start < i {
		m.next++
	}
	for k := m.next; k < len(m.nodes) && m.nodes[k].Span.Start == i; k++ {
		// A component's name and its bound attributes are markup.
		if n := m.nodes[k]; n.Kind != blade.KindComponent && n.Kind != blade.KindBoundAttribute {
			return n.Span.End, true
		}
	}
	return 0, false
}

func (m *markup) event(name blade.Span, event tagEvent, at int) {
	if m.onTag != nil {
		m.onTag(name, event, at)
	}
}

func tagName(src string, i int) blade.Span {
	name := blade.Span{Start: i, End: i}
	for name.End < len(src) && !isSpace(src[name.End]) && src[name.End] != '>' && src[name.End] != '/' {
		name.End++
	}
	return name
}

// tag reads the tag whose name starts at i and returns where reading goes
// on, or false once visit wants no more.
func (m *markup) tag(i, limit int, visit func(attribute) bool) (int, bool) {
	src := m.src
	name := tagName(src, i)
	i = name.End
	m.event(name, tagOpened, i)
	for i < len(src) && i <= limit {
		if end, ok := m.skip(i); ok {
			i = end
			continue
		}
		switch c := src[i]; {
		case c == '>':
			if src[i-1] == '/' {
				m.event(name, tagEmpty, i)
			}
			end := rawText(src, name, i+1)
			if end > i+1 && m.onRaw != nil {
				m.onRaw(blade.Span{Start: i + 1, End: end})
			}
			return end, true
		case c == '<':
			return i, true // the tag was never closed
		case isSpace(c) || strings.IndexByte(`/="'`, c) >= 0:
			i++
			continue
		}
		a := attribute{tag: name, name: blade.Span{Start: i}, closed: true}
		i = m.until(i, " \t\r\n\f=>/\"'<")
		a.name.End = i
		eq := i
		for eq < len(src) && isSpace(src[eq]) {
			eq++
		}
		if eq < len(src) && src[eq] == '=' {
			for i = eq + 1; i < len(src) && isSpace(src[i]); i++ {
			}
			a.hasValue = true
			if i < len(src) && (src[i] == '"' || src[i] == '\'') {
				end := m.until(i+1, src[i:i+1])
				a.value = blade.Span{Start: i + 1, End: end}
				a.closed = end < len(src)
				i = min(end+1, len(src))
			} else {
				a.value = blade.Span{Start: i, End: m.until(i, " \t\r\n\f>")}
				i = a.value.End
			}
		}
		if !visit(a) {
			return i, false
		}
	}
	return i, true
}

// until returns the offset of the first of stops at or after i that isn't in
// Blade, or the end of the view.
func (m *markup) until(i int, stops string) int {
	for i < len(m.src) {
		if end, ok := m.skip(i); ok {
			i = end
			continue
		}
		if strings.IndexByte(stops, m.src[i]) >= 0 {
			return i
		}
		i++
	}
	return i
}

// rawText returns where markup starts again after a tag that ends at i: past
// the closing tag of a script or a style, which hold no tags.
func rawText(src string, name blade.Span, i int) int {
	tag := src[name.Start:name.End]
	if !strings.EqualFold(tag, "script") && !strings.EqualFold(tag, "style") {
		return i
	}
	for i < len(src) {
		k := strings.Index(src[i:], "</")
		if k < 0 {
			break
		}
		i += k + len("</")
		if end := i + len(tag); end <= len(src) && strings.EqualFold(src[i:end], tag) {
			return i
		}
	}
	return len(src)
}

// after returns the offset just past the first sep at or after i, or the end.
func after(src, sep string, i int) int {
	if k := strings.Index(src[i:], sep); k >= 0 {
		return i + k + len(sep)
	}
	return len(src)
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}
