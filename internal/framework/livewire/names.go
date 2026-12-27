package livewire

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/types"
)

// Sources are the places an app's components come from: its config, and what
// its service providers register. The components themselves are in the symbol
// index, where each name is looked up as Livewire does.
type Sources struct {
	// ClassNamespaces are the PHP namespaces of class components, in the
	// order they're searched.
	ClassNamespaces []string
	// Locations are the directories of single-file and multi-file components.
	Locations []string
	// Namespaces are the prefixes of names such as `pages::settings`.
	Namespaces map[string]Namespace
	// Classes and Files are the components registered under a name of their
	// own: a class, or a single-file component's view or a multi-file one's
	// directory.
	Classes, Files map[string]string
	// App is the directory that holds the `App\` namespace.
	App string
	// Complete is set when no component can come from anywhere else, so one
	// not found doesn't exist.
	Complete bool
}

// Namespace is where the components written with a prefix are: a PHP
// namespace, a directory of view components, or both.
type Namespace struct{ Classes, Views string }

// Sources returns where the config says components are.
func (c Config) Sources() Sources {
	s := Sources{
		ClassNamespaces: []string{c.ClassNamespace},
		Locations:       slices.Clone(c.Locations),
		Namespaces:      map[string]Namespace{},
		Classes:         map[string]string{},
		Files:           map[string]string{},
	}
	for name, dir := range c.Namespaces {
		s.Namespaces[name] = Namespace{Views: dir}
	}
	return s
}

// zap marks a view component's file: `⚡counter.blade.php`. An editor may add
// a variation selector to it.
const zap = "⚡"

var zaps = []string{zap, zap + "\uFE0E", zap + "\uFE0F"}

func withoutZap(name string) string {
	if rest, ok := strings.CutPrefix(name, zap); ok {
		return strings.TrimPrefix(strings.TrimPrefix(rest, "\uFE0E"), "\uFE0F")
	}
	return name
}

// component returns the class of the component a name stands for, or nil. A
// class comes before a view component, as it does for Livewire.
func (v *Views) component(s Sources, name string) *symbols.Symbol {
	if strings.Contains(name, `\`) {
		return v.componentClass(strings.TrimPrefix(name, `\`))
	}
	if prefix, rest, ok := strings.Cut(name, "::"); ok {
		ns := s.Namespaces[prefix]
		if !plainName(rest) {
			return nil
		}
		if ns.Classes != "" {
			if class := v.classIn(ns.Classes, rest); class != nil {
				return class
			}
		}
		if ns.Views != "" {
			return v.viewIn(ns.Views, rest)
		}
		return nil
	}
	if class := s.Classes[name]; class != "" {
		return v.class(class)
	}
	if !plainName(name) {
		return nil
	}
	for _, ns := range s.ClassNamespaces {
		if class := v.classIn(ns, name); class != nil {
			return class
		}
	}
	// A component elsewhere goes by its whole class name: `app.widgets.stats`.
	if class := v.componentClass(studlyPath(name)); class != nil {
		return class
	}
	if file := s.Files[name]; file != "" {
		return v.viewAt(file)
	}
	for _, dir := range s.Locations {
		if class := v.viewIn(dir, name); class != nil {
			return class
		}
	}
	return nil
}

func (v *Views) class(fqn string) *symbols.Symbol {
	if sym := v.Index.Lookup(fqn); sym != nil && sym.Kind == symbols.KindClass {
		return sym
	}
	return nil
}

func (v *Views) componentClass(fqn string) *symbols.Symbol {
	if class := v.class(fqn); class != nil && IsComponent(v.Index, class.FQN) {
		return class
	}
	return nil
}

// classIn finds the class of a name in a namespace.
func (v *Views) classIn(ns, name string) *symbols.Symbol {
	for _, class := range classNames(name) {
		if sym := v.componentClass(ns + `\` + class); sym != nil {
			return sym
		}
	}
	return nil
}

// classNames are the classes a name can stand for: `posts` is Posts,
// Posts\Index or Posts\Posts.
func classNames(name string) [3]string {
	class := studlyPath(name)
	return [3]string{class, class + `\Index`, class + `\` + class[strings.LastIndexByte(class, '\\')+1:]}
}

// viewIn finds the view component of a name under a directory.
func (v *Views) viewIn(dir, name string) *symbols.Symbol {
	for _, path := range viewPaths(dir, name) {
		if class := v.multiFile(path); class != nil {
			return class
		}
	}
	for _, path := range viewPaths(dir, name) {
		if class := v.classOf(path + ".blade.php"); class != nil {
			return class
		}
	}
	return nil
}

// viewAt finds the component registered with the path of its view, or of its
// directory.
func (v *Views) viewAt(path string) *symbols.Symbol {
	if class := v.classOf(path); class != nil {
		return class
	}
	return v.multiFile(path)
}

// multiFile returns the class of the multi-file component in a directory:
// `⚡upload/upload.php`.
func (v *Views) multiFile(dir string) *symbols.Symbol {
	return v.classOf(multiFileClass(dir))
}

func multiFileClass(dir string) string {
	return filepath.Join(dir, withoutZap(filepath.Base(dir))+".php")
}

func (v *Views) classOf(path string) *symbols.Symbol {
	return componentClassIn(v.Index, symbols.PathToURI(path))
}

// viewPaths are the paths a view component of a name can have in a directory,
// without their extension, in the order Livewire looks for them: `posts` is
// ⚡posts, posts/⚡index or posts/⚡posts, then the same with no ⚡.
func viewPaths(dir, name string) []string {
	parts := strings.Split(name, ".")
	last := parts[len(parts)-1]
	parent := filepath.Join(dir, filepath.Join(parts[:len(parts)-1]...))
	own := filepath.Join(parent, last)
	places := [][2]string{{parent, last}, {own, "index"}, {own, last}}
	paths := make([]string, 0, len(places)*(len(zaps)+1))
	for _, p := range places {
		for _, mark := range zaps {
			paths = append(paths, filepath.Join(p[0], mark+p[1]))
		}
	}
	for _, p := range places {
		paths = append(paths, filepath.Join(p[0], p[1]))
	}
	return paths
}

// plainName reports whether a name is made of parts with something in each,
// and nothing a class or a file couldn't be called.
func plainName(name string) bool {
	part := false
	for i := 0; i < len(name); i++ {
		switch c := name[i]; {
		case parser.IsIdentByte(c) || c == '-':
			part = part || c != '-' && c != '_'
		case c == '.' && part:
			part = false
		default:
			return false
		}
	}
	return part
}

// studlyPath turns `comments.comment-section` into `Comments\CommentSection`.
func studlyPath(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	start := true
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c == '.':
			b.WriteByte('\\')
			start = true
			continue
		case c == '-' || c == '_':
			start = true
			continue
		case start && 'a' <= c && c <= 'z':
			c -= 'a' - 'A'
		}
		start = false
		b.WriteByte(c)
	}
	return b.String()
}

// ComponentItems offers the components whose name starts with prefix.
func (v *Views) ComponentItems(prefix string) []Item {
	if v == nil || v.Sources == nil {
		return nil
	}
	s := v.Sources()
	found := map[string]*symbols.Symbol{}
	add := func(name string, class *symbols.Symbol) {
		if class != nil && found[name] == nil && strings.HasPrefix(name, prefix) {
			found[name] = class
		}
	}
	for name, class := range s.Classes {
		add(name, v.class(class))
	}
	for name, path := range s.Files {
		add(name, v.viewAt(path))
	}
	for _, class := range v.Index.GetDescendants(Component) {
		if class.IsAbstract() {
			continue
		}
		declared := []*symbols.Symbol{class}
		if anonymous(class) {
			declared = v.Index.Definitions(class.FQN) // see componentClassIn
		}
		for _, class := range declared {
			s.names(class, func(name string) { add(name, class) })
		}
	}
	items := make([]Item, 0, len(found))
	for _, name := range slices.Sorted(maps.Keys(found)) {
		items = append(items, Item{Label: name, Insert: name, Class: true, Detail: displayName(found[name])})
	}
	return items
}

// names calls add with each name a component has by where it is.
func (s Sources) names(class *symbols.Symbol, add func(string)) {
	if !anonymous(class) {
		for _, ns := range s.ClassNamespaces {
			if name, ok := nameInNamespace(ns, class.FQN); ok {
				add(name)
			}
		}
		for prefix, ns := range s.Namespaces {
			if name, ok := nameInNamespace(ns.Classes, class.FQN); ok {
				add(prefix + "::" + name)
			}
		}
		return
	}
	path, err := symbols.URIToPath(class.URI)
	if err != nil {
		return
	}
	for _, dir := range s.Locations {
		if name, ok := nameInDir(dir, path); ok {
			add(name)
		}
	}
	for prefix, ns := range s.Namespaces {
		if name, ok := nameInDir(ns.Views, path); ok {
			add(prefix + "::" + name)
		}
	}
}

// nameInNamespace names a class as Livewire does. ok is false for one outside
// the namespace, or whose name doesn't lead back to it.
func nameInNamespace(ns, fqn string) (string, bool) {
	rel, ok := strings.CutPrefix(fqn, ns+`\`)
	if ns == "" || !ok {
		return "", false
	}
	parts := strings.Split(rel, `\`)
	for i, p := range parts {
		parts[i] = kebab(p)
	}
	name := strings.Join(parts, ".")
	if studlyPath(name) != rel {
		return "", false
	}
	if len(parts) > 1 {
		name = strings.TrimSuffix(name, ".index")
	}
	return name, true
}

// nameInDir names the view component whose class is in the file at path.
func nameInDir(dir, path string) (string, bool) {
	rel, err := filepath.Rel(dir, path)
	if dir == "" || err != nil {
		return "", false
	}
	view, single := strings.CutSuffix(rel, ".blade.php")
	if !single {
		view = filepath.Dir(rel)
		if multiFileClass(view) != rel {
			return "", false
		}
	}
	parts := strings.Split(filepath.ToSlash(view), "/")
	last := len(parts) - 1
	parts[last] = withoutZap(parts[last])
	if last > 0 && (parts[last] == "index" || parts[last] == parts[last-1]) {
		parts = parts[:last]
	}
	name := strings.Join(parts, ".")
	return name, plainName(name)
}

func anonymous(class *symbols.Symbol) bool {
	return strings.Contains(class.FQN, parser.AnonymousClassName)
}

// displayName tells the user which component this is.
func displayName(class *symbols.Symbol) string {
	if anonymous(class) {
		return blade.ViewPath(class.URI)
	}
	return class.FQN
}

// ComponentTarget returns the component a name stands for.
func (v *Views) ComponentTarget(name string) (Target, bool) {
	if v == nil || v.Sources == nil {
		return Target{}, false
	}
	class := v.component(v.Sources(), name)
	if class == nil {
		return Target{}, false
	}
	var doc strings.Builder
	doc.WriteString("Livewire component `" + name + "`")
	if !anonymous(class) {
		doc.WriteString("\n\n`" + class.FQN + "`")
	}
	if view := v.viewOf(class); view != "" {
		doc.WriteString("\n\nView `" + blade.ViewPath(view) + "`")
	}
	if params := v.parameters(class.FQN); len(params) > 0 {
		doc.WriteString("\n\nAttributes:\n")
		for _, p := range params {
			doc.WriteString("\n- `" + p.attribute + "`" + p.describe())
		}
	}
	return Target{Doc: doc.String(), Declared: &Location{URI: class.URI, Range: class.Range}}, true
}

// viewOf returns the view a component renders, or "" when it isn't known.
func (v *Views) viewOf(class *symbols.Symbol) string {
	switch {
	case strings.HasSuffix(class.URI, ".blade.php"):
		return class.URI
	case anonymous(class):
		return strings.TrimSuffix(class.URI, ".php") + ".blade.php"
	case v.View != nil:
		return v.View(class)
	}
	return ""
}

// parameter is something a component's tag can pass it.
type parameter struct {
	name      string // the PHP name, without `$`
	attribute string // as written on the tag
	typ       *types.Shared
	def       string
	// property is the public property it sets, or nil for a parameter of
	// mount alone.
	property *symbols.Symbol
	mount    *symbols.Symbol
}

func (p parameter) describe() string {
	text := ""
	if p.typ != nil {
		text = " " + p.typ.Text()
	}
	if p.def != "" {
		text += " = `" + p.def + "`"
	}
	return text
}

// parameters returns what a component takes from its tag: the parameters of
// its mount(), and of the mountTrait() of its traits, then its other public
// properties.
func (v *Views) parameters(class string) []parameter {
	var params []parameter
	at := map[string]int{}
	mount := func(m *symbols.Symbol) {
		for _, p := range m.Params {
			name := strings.TrimPrefix(p.Name, "$")
			if _, dup := at[name]; !dup && !p.IsVariadic {
				at[name] = len(params)
				params = append(params, parameter{name: name, typ: p.Type, def: p.DefaultValue, mount: m})
			}
		}
	}
	for _, m := range v.Index.ClassMembersNamed(class, "mount") {
		if m.Kind == symbols.KindMethod {
			mount(m)
			break
		}
	}
	members := v.Index.GetClassMembers(class)
	for _, m := range members {
		if trait := m.ParentFQN[strings.LastIndexByte(m.ParentFQN, '\\')+1:]; m.Kind == symbols.KindMethod && m.Name == "mount"+trait {
			mount(m)
		}
	}
	for _, item := range propertyItems(v.Index, class) {
		if i, dup := at[item.Label]; dup {
			params[i].property = item.Symbol
			continue
		}
		params = append(params, parameter{name: item.Label, typ: item.Symbol.Type, def: item.Symbol.Value(), property: item.Symbol})
	}
	for i := range params {
		params[i].attribute = attributeName(params[i].name)
	}
	return params
}

// attributeName writes a parameter's name as an attribute: in kebab case,
// unless Livewire would read another name back.
func attributeName(name string) string {
	if k := kebab(name); parameterName(k) == name {
		return k
	}
	return name
}

// parameterName is the name Livewire gives an attribute: camel case when it
// has a dash in it.
func parameterName(attribute string) string {
	if !strings.Contains(attribute, "-") {
		return attribute
	}
	name := studlyPath(attribute)
	if name != "" && 'A' <= name[0] && name[0] <= 'Z' {
		name = string(name[0]+'a'-'A') + name[1:]
	}
	return name
}
