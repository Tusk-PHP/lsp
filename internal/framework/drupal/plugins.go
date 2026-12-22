package drupal

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const (
	// pluginAttributeFQN is what every plugin attribute implements: those
	// that extend Plugin, and PluginID's, such as the views handlers'.
	pluginAttributeFQN = `Drupal\Component\Plugin\Attribute\AttributeInterface`
	// pluginAnnotationFQN is what every plugin annotation implements.
	pluginAnnotationFQN = `Drupal\Component\Annotation\AnnotationInterface`
	// bundleAttributeFQN declares a bundle's class. It extends an entity
	// type's attribute, but its first argument is another entity type's id.
	bundleAttributeFQN = `Drupal\Core\Entity\Attribute\Bundle`
)

// ElementPlugins are the render elements, the plugins a render array's
// '#type' names.
var ElementPlugins = PluginType{
	Dir:        "Element",
	Attribute:  `Drupal\Core\Render\Attribute\RenderElement`,
	Annotation: `Drupal\Core\Render\Annotation\RenderElement`,
}

// Plugin is a plugin a class declares, with an attribute or, for Drupal 10,
// an annotation in its doc comment.
type Plugin struct {
	ID    string
	Class string
	URI   string
	// derives is set for a plugin with a deriver, whose ids are
	// <ID>:<derivative>.
	derives bool
	// dir is where the class is below its extension's namespace, such as
	// Plugin/Block, which is how Drupal finds it.
	dir string
	// attribute is the name of the attribute that declares it, or ""
	// when annotation, a name as written after the last \, does.
	attribute  string
	annotation string
	// links are an entity type's links, by the last part of the name of the
	// route each has.
	links []string
}

// inTests reports whether a test module declares the plugin. Drupal finds
// those only when it runs tests.
func (p Plugin) inTests() bool { return isTestFile(p.URI) }

func isTestFile(uri string) bool { return strings.Contains(uri, "/tests/") }

// PluginType is the plugins one manager finds. The zero value is a type that
// isn't known.
type PluginType struct {
	// Dir is the folder below each extension's namespace the classes are in,
	// such as Plugin/Block.
	Dir string
	// Attribute and Annotation declare them, or an attribute or annotation
	// that extends one; "" when the manager's code doesn't tell.
	Attribute  string
	Annotation string
	// open is set when Dir is only the start of the folder's path, the rest
	// being an argument of the manager's constructor; byArgument when that is
	// its first argument.
	open       bool
	byArgument bool
}

// Plugins knows the plugins a Drupal project's classes declare, from the
// symbols the index holds, and the type of plugin each manager finds, from
// its constructor.
type Plugins struct {
	mu    sync.RWMutex
	scans symbols.FileScans
	files map[string][]Plugin
	byID  map[string][]Plugin
	// constructors holds the managers' constructors read so far, by folded
	// class name.
	constructors map[string]managerConstructor
	// handlers holds the entity types' handlers read so far, by folded
	// class name.
	handlers map[string]entityHandlers
}

// NewPlugins returns an empty index of plugins.
func NewPlugins() *Plugins {
	return &Plugins{files: make(map[string][]Plugin), byID: make(map[string][]Plugin), constructors: make(map[string]managerConstructor), handlers: make(map[string]entityHandlers)}
}

// DiscoverPlugins finds the plugins every indexed file declares.
func DiscoverPlugins(index *symbols.Index) *Plugins {
	p := NewPlugins()
	for _, uri := range index.GetAllFileURIs() {
		if found := pluginsIn(index.GetFileSymbols(uri)); len(found) > 0 {
			p.files[uri] = found
			for _, plugin := range found {
				p.byID[plugin.ID] = append(p.byID[plugin.ID], plugin)
			}
		}
	}
	return p
}

// Scan reads the plugins of every indexed file again. A file UpdateFile was
// called for meanwhile stays current.
func (p *Plugins) Scan(index *symbols.Index) {
	if p == nil {
		return
	}
	scan := p.scans.Begin(&p.mu)
	defer p.scans.End(&p.mu, scan)
	p.finishScan(scan, DiscoverPlugins(index), index)
}

func (p *Plugins) finishScan(scan *symbols.FileScan, found *Plugins, index *symbols.Index) {
	p.scans.Finish(&p.mu, scan, func(uri, _ string) { found.UpdateFile(index, uri) }, func() {
		p.files, p.byID, p.constructors, p.handlers = found.files, found.byID, found.constructors, found.handlers
	})
}

// UpdateFile reads again what uri declares after it was re-indexed, or
// forgets it when it was removed.
func (p *Plugins) UpdateFile(index *symbols.Index, uri string) {
	if p == nil {
		return
	}
	found := pluginsIn(index.GetFileSymbols(uri))
	p.mu.Lock()
	defer p.mu.Unlock()
	p.scans.Updated(uri, "")
	for class, constructor := range p.constructors {
		if constructor.class.URI == uri {
			delete(p.constructors, class)
		}
	}
	for _, plugin := range p.files[uri] {
		delete(p.handlers, token.FoldName(plugin.Class))
		// A new slice: Find reads the old one without the lock.
		rest := slices.DeleteFunc(slices.Clone(p.byID[plugin.ID]), func(other Plugin) bool { return other.URI == uri })
		if len(rest) == 0 {
			delete(p.byID, plugin.ID)
		} else {
			p.byID[plugin.ID] = rest
		}
	}
	if len(found) == 0 {
		delete(p.files, uri)
		return
	}
	p.files[uri] = found
	for _, plugin := range found {
		p.byID[plugin.ID] = append(slices.Clip(p.byID[plugin.ID]), plugin)
	}
}

// Find returns the plugin of a type an id names. The id of a derivative,
// <base>:<derivative>, names the plugin that derives it, when no class
// declares it itself. It reports false when the type isn't known, or when
// the id is in several of the types it may be.
func (p *Plugins) Find(index *symbols.Index, typ PluginType, id string) (Plugin, bool) {
	if p == nil || typ == (PluginType{}) {
		return Plugin{}, false
	}
	matching := newPluginMatcher(index, typ)
	if found := matching.of(p.named(id)); len(found) > 0 {
		return pick(found, typ)
	}
	base, _, derived := strings.Cut(id, ":")
	if !derived {
		return Plugin{}, false
	}
	found := slices.DeleteFunc(matching.of(p.named(base)), func(plugin Plugin) bool { return !plugin.derives })
	return pick(found, typ)
}

func (p *Plugins) named(id string) []Plugin {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.byID[id]
}

// pick chooses among the plugins of one id. Drupal keeps one of them, and
// a class outside test modules comes first.
func pick(found []Plugin, typ PluginType) (Plugin, bool) {
	if len(found) == 0 {
		return Plugin{}, false
	}
	slices.SortFunc(found, comparePlugins)
	first := found[0]
	if typ.open && slices.ContainsFunc(found, func(other Plugin) bool { return other.Class != first.Class && other.inTests() == first.inTests() }) {
		return Plugin{}, false
	}
	return first, true
}

// comparePlugins orders plugins by id, and those of one id by which is more
// likely meant: not in a test module, then declared by an attribute.
func comparePlugins(a, b Plugin) int {
	return cmp.Or(strings.Compare(a.ID, b.ID), compareBool(a.inTests(), b.inTests()), compareBool(a.attribute == "", b.attribute == ""), strings.Compare(a.URI, b.URI))
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

// StartingWith lists the plugins of a type whose ids start with partial,
// whatever its case, one for each id, in order; those of every type when
// the type isn't known. A test module's are left out unless uri, the file
// they're for, is a test's too.
func (p *Plugins) StartingWith(index *symbols.Index, typ PluginType, partial, uri string) []Plugin {
	var found []Plugin
	tests := isTestFile(uri)
	p.mu.RLock()
	for _, plugins := range p.files {
		for _, plugin := range plugins {
			if len(plugin.ID) >= len(partial) && strings.EqualFold(plugin.ID[:len(partial)], partial) && (tests || !plugin.inTests()) { // not a PHP name
				found = append(found, plugin)
			}
		}
	}
	p.mu.RUnlock()
	found = newPluginMatcher(index, typ).of(found)
	slices.SortFunc(found, comparePlugins)
	return slices.CompactFunc(found, func(a, b Plugin) bool { return a.ID == b.ID })
}

// pluginMatcher tells which plugins are of a type, remembering what it
// learned about the attributes and annotations that declare them.
type pluginMatcher struct {
	index       *symbols.Index
	typ         PluginType
	attributes  map[string]bool
	annotations map[string]bool
}

func newPluginMatcher(index *symbols.Index, typ PluginType) *pluginMatcher {
	return &pluginMatcher{index: index, typ: typ, attributes: make(map[string]bool)}
}

// of returns the plugins of the type, in a new slice.
func (m *pluginMatcher) of(plugins []Plugin) []Plugin {
	var out []Plugin
	for _, plugin := range plugins {
		if m.inFolder(plugin.dir) && m.declares(plugin) {
			out = append(out, plugin)
		}
	}
	return out
}

func (m *pluginMatcher) inFolder(dir string) bool {
	rest, ok := strings.CutPrefix(dir, m.typ.Dir)
	return ok && (rest == "" || rest[0] == '/' || m.typ.open || m.typ.Dir == "")
}

func (m *pluginMatcher) declares(plugin Plugin) bool {
	if plugin.attribute == "" {
		return m.annotationNames()[plugin.annotation]
	}
	declares, known := m.attributes[plugin.attribute]
	if !known {
		declares = m.index.IsSubtypeOf(plugin.attribute, cmp.Or(m.typ.Attribute, pluginAttributeFQN))
		m.attributes[plugin.attribute] = declares
	}
	return declares
}

// annotationNames are the short names of the annotations that declare the
// type: Drupal reads an annotation by its short name.
func (m *pluginMatcher) annotationNames() map[string]bool {
	if m.annotations == nil {
		base := cmp.Or(m.typ.Annotation, pluginAnnotationFQN)
		m.annotations = map[string]bool{ast.LastSegment(base): true}
		for _, fqn := range m.index.Implementations(base) {
			m.annotations[ast.LastSegment(fqn)] = true
		}
	}
	return m.annotations
}

// pluginsIn reads the plugins one file's classes may declare. Whether an
// attribute or annotation is a plugin's depends on other files, so a
// pluginMatcher tells that when it's asked.
func pluginsIn(syms []*symbols.Symbol) []Plugin {
	var out []Plugin
	for _, class := range syms {
		if class.Kind != symbols.KindClass || len(class.Attributes()) == 0 && !strings.Contains(class.DocComment, "@") {
			continue
		}
		dir := discoveryFolder(class.FQN)
		if dir == "" {
			continue
		}
		for i := range class.Attributes() {
			attr := &class.Attributes()[i]
			if token.EqualFold(attr.FQN, bundleAttributeFQN) {
				continue
			}
			if id := pluginID(class, attr); id != "" {
				_, derives := attr.Args.Get("deriver", -1)
				out = append(out, Plugin{ID: id, Class: class.FQN, URI: class.URI, derives: derives, dir: dir, attribute: attr.FQN, links: linksIn(attr)})
			}
		}
		for _, a := range annotationsIn(class.DocComment) {
			out = append(out, Plugin{ID: a.id, Class: class.FQN, URI: class.URI, derives: a.derives, dir: dir, annotation: a.name, links: a.links})
		}
	}
	return out
}

// pluginID is the id an attribute gives a plugin: its id argument, or the
// first, as a string or a constant of the class itself.
func pluginID(class *symbols.Symbol, attr *symbols.Attribute) string {
	value, ok := attr.Args.Get("id", 0)
	if !ok {
		return ""
	}
	value = strings.TrimSpace(value)
	if owner, name, isConstant := strings.Cut(value, "::"); isConstant {
		if !token.EqualFold(owner, "self") && !token.EqualFold(owner, class.Name) {
			return ""
		}
		value = ""
		for _, member := range class.Children {
			if member.Kind == symbols.KindConstant && member.Name == name {
				value = member.Value()
			}
		}
	}
	id, _ := parser.StringLiteral(value)
	return id
}

// discoveryFolder is where a class is below the namespace Drupal looks for
// plugins in: an extension's, Drupal\<extension>, or a component's,
// Drupal\Core\<component>. It is "" for a class directly in one, for a test
// and outside Drupal.
func discoveryFolder(fqn string) string {
	rest, ok := strings.CutPrefix(fqn, `Drupal\`)
	if !ok {
		return ""
	}
	owner, rest, _ := strings.Cut(rest, `\`)
	switch owner {
	case "Core", "Component":
		_, rest, _ = strings.Cut(rest, `\`)
		// Some managers add a namespace further down, such as
		// Drupal\Core\Config\Action.
		if i := strings.Index(rest, `\Plugin\`); i >= 0 {
			rest = rest[i+1:]
		}
	case "Tests", "KernelTests", "FunctionalTests", "FunctionalJavascriptTests", "BuildTests", "TestTools":
		return ""
	}
	end := strings.LastIndexByte(rest, '\\')
	if end < 0 {
		return ""
	}
	return strings.ReplaceAll(rest[:end], `\`, "/")
}

// annotation is a Doctrine annotation of a doc comment that has an id: its
// id value, or the one it's given without a name. name is what follows the
// last \ of its name.
type annotation struct {
	name    string
	id      string
	derives bool
	links   []string
}

// annotationsIn reads the annotations of a doc comment that start a line,
// such as @Block(id = "…") or @ViewsJoin("…"). It reads the comment once,
// whatever is in it.
func annotationsIn(doc string) []annotation {
	var out []annotation
	var found annotation
	readAnnotations(doc, func(name string, keys []string, value string) {
		switch {
		case keys == nil:
			// The annotation is closed.
			if found.name = name; found.id != "" {
				out = append(out, found)
			}
			found = annotation{}
		case len(keys) == 1 && (keys[0] == "id" || keys[0] == ""):
			found.id = cmp.Or(found.id, value)
		case len(keys) == 1 && keys[0] == "deriver":
			found.derives = true
		case len(keys) == 2 && keys[0] == "links":
			found.links = append(found.links, linkRouteName(keys[1]))
		}
	})
	return out
}

// readAnnotations calls visit for each string in the annotations that start
// a line of a doc comment, with the keys that lead to it, "" for a value
// without one, and with nil keys once an annotation is closed. keys is
// visit's until it returns.
func readAnnotations(doc string, visit func(name string, keys []string, value string)) {
	lineStart := true
	for i := 0; i < len(doc); {
		switch c := doc[i]; {
		case c == '\n':
			lineStart = true
			i++
		case c == '@' && lineStart:
			lineStart = false
			end := i + 1
			for end < len(doc) && (isWordByte(doc[end]) || doc[end] == '\\') {
				end++
			}
			name := ast.LastSegment(doc[i+1 : end])
			i = end
			if name == "" || end == len(doc) || doc[end] != '(' {
				continue
			}
			i = readAnnotation(doc, end+1, func(keys []string, value string) { visit(name, keys, value) })
			if i < 0 {
				return
			}
			visit(name, nil, "")
		default:
			lineStart = lineStart && (c == ' ' || c == '\t' || c == '\r' || c == '*' || c == '/')
			i++
		}
	}
}

// readAnnotation reads an annotation's strings from after its parenthesis,
// and returns where they end, or -1 when they aren't closed. A quote inside
// a string is written twice.
func readAnnotation(doc string, i int, visit func(keys []string, value string)) int {
	keys := []string{""}
	for i < len(doc) {
		switch c := doc[i]; {
		case c == '"':
			start := i + 1
			for i++; i < len(doc) && doc[i] != '"'; i++ {
			}
			if i == len(doc) {
				return -1
			}
			value := doc[start:i]
			i++
			if next := skipAnnotationSpace(doc, i); next < len(doc) && doc[next] == '=' {
				keys[len(keys)-1] = value
				i = next
				continue
			}
			visit(keys, value)
			continue
		case c == '(' || c == '{':
			keys = append(keys, "")
		case c == ')' || c == '}':
			if keys = keys[:len(keys)-1]; len(keys) == 0 {
				return i + 1
			}
		case c == ',':
			keys[len(keys)-1] = ""
		case isWordByte(c):
			start := i
			for i < len(doc) && isWordByte(doc[i]) {
				i++
			}
			if next := skipAnnotationSpace(doc, i); next < len(doc) && doc[next] == '=' {
				keys[len(keys)-1] = doc[start:i]
				i = next
			}
			continue
		}
		i++
	}
	return -1
}

// skipAnnotationSpace is where the next text after i is, past spaces, line
// breaks and the * that starts a doc comment's line.
func skipAnnotationSpace(doc string, i int) int {
	for i < len(doc) && strings.IndexByte(" \t\r\n*", doc[i]) >= 0 {
		i++
	}
	return i
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
