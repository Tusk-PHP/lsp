package drupal

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

const (
	routingSuffix  = ".routing.yml"
	routeCallbacks = "route_callbacks"
)

// YAMLReferenceKind is what a value in a routing or links file refers to.
type YAMLReferenceKind int

const (
	// RouteReference names a route.
	RouteReference YAMLReferenceKind = iota + 1
	// CallableReference names a class or service, and usually a method.
	CallableReference
	// EntityFormReference names an entity type and one of its forms.
	EntityFormReference
	// EntityListReference names an entity type whose list is shown.
	EntityListReference
)

// YAMLReference is a value of a routing or links file that names something
// else, with the cursor in it. Text is the whole value and Partial the part
// of it before the cursor.
type YAMLReference struct {
	Kind    YAMLReferenceKind
	Text    string
	Partial string
	// Class is a callable's class or service, or an entity type's id. Method
	// is the callable's method, "" when it has none, or the entity form's
	// operation. OnMethod is set when the cursor is on a callable's method.
	Class    string
	Method   string
	OnMethod bool
}

// routingKeys and linksKeys are the keys of the two kinds of file whose
// values refer to something.
var (
	routingKeys = map[string]YAMLReferenceKind{
		"_controller":     CallableReference,
		"_form":           CallableReference,
		"_title_callback": CallableReference,
		"_custom_access":  CallableReference,
		routeCallbacks:    CallableReference,
		"_entity_form":    EntityFormReference,
		"_entity_list":    EntityListReference,
		"alias":           RouteReference,
	}
	linksKeys = map[string]YAMLReferenceKind{
		"route_name": RouteReference,
		"base_route": RouteReference,
		"appears_on": RouteReference,
	}
)

// referenceKeys are the keys whose values refer to something in the file at
// uri: an extension's <name>.routing.yml, or its <name>.links.menu.yml,
// .links.task.yml, .links.action.yml or .links.contextual.yml.
func referenceKeys(uri string) map[string]YAMLReferenceKind {
	if strings.HasSuffix(uri, routingSuffix) {
		return routingKeys
	}
	for _, kind := range []string{"menu", "task", "action", "contextual"} {
		if strings.HasSuffix(uri, ".links."+kind+".yml") {
			return linksKeys
		}
	}
	return nil
}

// YAMLReferenceAt reads the reference at pos of a routing or links file.
func YAMLReferenceAt(uri, source string, pos textpos.Position) (YAMLReference, bool) {
	keys := referenceKeys(uri)
	if keys == nil {
		return YAMLReference{}, false
	}
	key, text, partial, ok := yamlValueAt(source, pos)
	if !ok || keys[key] == 0 {
		return YAMLReference{}, false
	}
	ref := YAMLReference{Kind: keys[key], Text: text, Partial: partial}
	switch ref.Kind {
	case CallableReference:
		separator := "::"
		at := strings.Index(text, separator)
		if at < 0 {
			separator = ":"
			at = strings.Index(text, separator)
		}
		ref.Class = text
		if at >= 0 {
			ref.Class, ref.Method = text[:at], text[at+len(separator):]
			ref.OnMethod = len(partial) >= at+len(separator)
		}
		ref.Class = strings.TrimPrefix(ref.Class, `\`)
	case EntityFormReference:
		ref.Class, ref.Method, ok = strings.Cut(text, ".")
		if !ok {
			ref.Method = "default"
		}
	case EntityListReference:
		ref.Class = text
	}
	return ref, true
}

// yamlValueAt reads the scalar at pos and the key it's the value of, or in
// the list of. A value not written yet is empty.
func yamlValueAt(source string, pos textpos.Position) (key, text, partial string, ok bool) {
	start := 0
	for range pos.Line {
		i := strings.IndexByte(source[start:], '\n')
		if i < 0 {
			return "", "", "", false
		}
		start += i + 1
	}
	line, _, _ := strings.Cut(source[start:], "\n")
	line = strings.TrimSuffix(line, "\r")
	if pos.Character > len(line) {
		return "", "", "", false
	}
	// empty is set while the last thing read before the cursor waits for a
	// value.
	empty := false
	end := scanYAMLLine(line, func(s yamlScalar) {
		switch {
		case s.end < pos.Character:
			empty = s.isKey
			key = s.key
			if s.isKey {
				key = s.text(line)
			}
		case s.start > pos.Character || s.isKey:
			if s.start <= pos.Character {
				empty = false
			}
		default:
			ok, key = true, s.key
			text, partial = s.text(line), s.decode(line[s.start:pos.Character])
		}
	})
	if indent, isItem := listItem(line); isItem && key == "" {
		key = listKey(source[:start], indent)
		empty = empty || strings.TrimSpace(line[indent+1:]) == ""
	}
	if !ok && empty && pos.Character <= end && isYAMLSpace(line, pos.Character-1) {
		ok = true
	}
	return key, text, partial, ok && key != ""
}

// listItem reports whether a line is an item of a block list, and how far
// it's indented.
func listItem(line string) (indent int, ok bool) {
	indent = len(line) - len(strings.TrimLeft(line, " "))
	rest := line[indent:]
	return indent, strings.HasPrefix(rest, "- ") || rest == "-"
}

// listKey is the key of the block list an item indented by indent is in,
// read upwards from the text before the item.
func listKey(before string, indent int) string {
	for before != "" {
		before = strings.TrimSuffix(before, "\n")
		at := strings.LastIndexByte(before, '\n') + 1
		line := strings.TrimSuffix(before[at:], "\r")
		before = before[:at]
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "" || trimmed[0] == '#' {
			continue
		}
		own, isItem := listItem(line)
		if own > indent || own == indent && isItem {
			continue
		}
		key := ""
		scanYAMLLine(line, func(s yamlScalar) {
			key = ""
			if s.isKey {
				key = s.text(line)
			}
		})
		return key
	}
	return ""
}

func isYAMLSpace(line string, i int) bool {
	return i >= 0 && (line[i] == ' ' || line[i] == '\t')
}

// yamlScalar is a scalar of a line: line[start:end], without its quotes.
// key is the key it's the value of on the same line, or "".
type yamlScalar struct {
	key        string
	start, end int
	quote      byte
	isKey      bool
}

func (s yamlScalar) text(line string) string { return s.decode(line[s.start:s.end]) }

// decode undoes the escapes class names are written with.
func (s yamlScalar) decode(text string) string {
	switch s.quote {
	case '"':
		return strings.ReplaceAll(text, `\\`, `\`)
	case '\'':
		return strings.ReplaceAll(text, `''`, `'`)
	}
	return text
}

// scanYAMLLine calls visit for each scalar of a line, in order, whether in
// block style or in a flow mapping or list, and returns where the line's
// comment starts, or its length. It reads the line once.
func scanYAMLLine(line string, visit func(yamlScalar)) int {
	type level struct {
		list bool
		key  string
	}
	var flow []level
	key := ""
	for i := 0; i < len(line); {
		switch c := line[i]; {
		case c == ' ' || c == '\t':
			i++
		case c == '#' && (i == 0 || isYAMLSpace(line, i-1)):
			return i
		case c == '-' && key == "" && len(flow) == 0 && (i+1 == len(line) || line[i+1] == ' '):
			i++
		case c == '&' || c == '!':
			// An anchor or a tag comes before a value.
			for i < len(line) && !isYAMLSpace(line, i) {
				i++
			}
		case c == '[' || c == '{':
			flow = append(flow, level{list: c == '[', key: key})
			if c == '{' {
				key = ""
			}
			i++
		case (c == ']' || c == '}') && len(flow) > 0:
			key = flow[len(flow)-1].key
			flow = flow[:len(flow)-1]
			i++
		case c == ',' && len(flow) > 0:
			if !flow[len(flow)-1].list {
				key = ""
			}
			i++
		default:
			s := yamlScalar{key: key, start: i}
			if c == '\'' || c == '"' {
				s.quote = c
				s.start++
				s.end = closingQuote(line, s.start, c)
				i = min(s.end+1, len(line))
			} else {
				i = plainEnd(line, i, len(flow) > 0)
				s.end = s.start + len(strings.TrimRight(line[s.start:i], " \t"))
			}
			next := i
			for next < len(line) && isYAMLSpace(line, next) {
				next++
			}
			if next < len(line) && line[next] == ':' {
				s.isKey = true
				key = s.text(line)
				i = next + 1
			}
			visit(s)
		}
	}
	return len(line)
}

// closingQuote is where the quote that closes a string is, or the line's
// end.
func closingQuote(line string, i int, quote byte) int {
	for ; i < len(line); i++ {
		switch {
		case line[i] == '\\' && quote == '"':
			i++
		case line[i] == quote && quote == '\'' && i+1 < len(line) && line[i+1] == quote:
			i++
		case line[i] == quote:
			return i
		}
	}
	return len(line)
}

// plainEnd is where a scalar without quotes ends: at a comment, at the colon
// after a key, or in a flow collection at its punctuation. It is always past
// i.
func plainEnd(line string, i int, inFlow bool) int {
	for i++; i < len(line); i++ {
		switch c := line[i]; {
		case c == ':' && (i+1 == len(line) || isYAMLSpace(line, i+1)):
			return i
		case c == '#' && isYAMLSpace(line, i-1):
			return i
		case inFlow && strings.IndexByte(",[]{}", c) >= 0:
			return i
		}
	}
	return len(line)
}

// readRouting reads the routes a routing file declares, without their URI,
// and the callables of its route_callbacks.
func readRouting(source string) (routes []Route, callbacks []string) {
	current := -1
	inCallbacks := false
	childIndent := -1
	lineNo := -1
	for line := range strings.Lines(source) {
		lineNo++
		line = strings.TrimRight(line, "\r\n")
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "" || trimmed[0] == '#' {
			continue
		}
		indent := len(line) - len(trimmed)
		_, isItem := listItem(line)
		if indent == 0 && !isItem {
			current, inCallbacks, childIndent = -1, false, -1
		} else if childIndent < 0 {
			childIndent = indent
		}
		scanYAMLLine(line, func(s yamlScalar) {
			text := s.text(line)
			atTop := indent == 0 && !isItem
			switch {
			case atTop && s.isKey && s.key == "" && current < 0 && !inCallbacks:
				if inCallbacks = text == routeCallbacks; !inCallbacks {
					routes = append(routes, Route{Name: text, Range: textpos.Range{
						Start: textpos.Position{Line: lineNo, Character: s.start},
						End:   textpos.Position{Line: lineNo, Character: s.end},
					}})
					current = len(routes) - 1
				}
			case s.isKey:
			case inCallbacks:
				callbacks = append(callbacks, text)
			case current < 0:
			case atTop && s.key == routes[current].Name:
				// name: text, which is no route.
				routes = routes[:current]
				current = -1
			case s.key == "path" && routes[current].Path == "" && (atTop || indent == childIndent):
				routes[current].Path = text
			}
		})
	}
	return routes, callbacks
}
