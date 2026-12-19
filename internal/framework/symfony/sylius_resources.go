package symfony

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Sylius' ResourceBundle registers services for every resource a bundle
// configures, at compile time: sylius.repository.promotion,
// sylius.factory.promotion, sylius.manager.promotion and
// sylius.controller.promotion for the `promotion` resource of
// sylius_promotion. No service file names them, so they are read from where
// the resources are configured: the defaults a bundle's
// DependencyInjection/Configuration.php declares, and the `resources` of its
// configuration in YAML, which override them.

// DriverDoctrineORM is ResourceBundle's Doctrine ORM driver, the only one
// whose default classes are known.
const DriverDoctrineORM = "doctrine/orm"

// Resource is one resource's classes as one file configures them: Name is
// its name within the bundle (promotion, promotion_translation), Path the
// keys it's under in `resources`, joined to make the name (a default under
// a prototype has a "*" key, which stands for any one key), Classes
// maps model, repository, factory, controller, interface and form to the
// class or %parameter% configured, and At is where Key, the resource's
// innermost key (translation, for promotion_translation), is written.
type Resource struct {
	Name    string
	Path    []string
	Key     string
	Classes map[string]string
	At      textpos.Position
}

// ResourceConfig is what a YAML file configures for one bundle's resources:
// the bundle's configuration key (sylius_promotion), the driver when the
// file sets one, and the resources. Env is set for a `when@<env>` block.
type ResourceConfig struct {
	Alias     string
	Env       string
	Driver    string
	Resources []Resource
}

// ResourceBundle is what a bundle's DependencyInjection declares about its
// resources: its configuration key, the application name its extension
// registers them under (sylius, for sylius.repository.*), its default
// driver ("" when it can't be read) and the defaults of each resource.
type ResourceBundle struct {
	Alias       string
	Application string
	Driver      string
	Defaults    []Resource
}

// ParseResourceBundle reads a bundle's Configuration.php and its extension's
// source. ok is false unless the extension registers resources under a
// literal application name and the configuration names its key.
func ParseResourceBundle(configuration, extension string, grammars phpparser.GrammarRange) (ResourceBundle, bool) {
	app, driver := registeredApplication(extension, grammars)
	if app == "" {
		return ResourceBundle{}, false
	}
	b := ResourceBundle{Application: app, Driver: driver}
	tree := parser.ParseTreeIn(configuration, grammars)
	file := parser.FileNodeOf(configuration, tree)
	lines := ast.NewLines(configuration)
	r := treeReader{src: configuration, file: file, lines: lines, resources: map[string]*Resource{}}
	ast.Walk(tree, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.New:
			if b.Alias == "" && n.Args != nil && len(n.Args.Args) > 0 && strings.HasSuffix(token.FoldName(n.Class.Bounds().Text(configuration)), "treebuilder") {
				b.Alias, _ = ast.StringValue(n.Args.Args[0].Value, configuration)
			}
		case *ast.MethodCall:
			r.chain(n)
			// The chain's arguments are read with it; a chain nested in
			// one is not a builder's.
			return false
		}
		return true
	})
	if b.Alias == "" {
		return ResourceBundle{}, false
	}
	if driver == "" {
		b.Driver = r.driver
	}
	for _, name := range r.order {
		b.Defaults = append(b.Defaults, *r.resources[name])
	}
	return b, true
}

// registeredApplication is the application name and driver an extension's
// registerResources() call passes; the driver is "" when it isn't a string
// (usually $config['driver']).
func registeredApplication(src string, grammars phpparser.GrammarRange) (app, driver string) {
	ast.Walk(parser.ParseTreeIn(src, grammars), func(n ast.Node) bool {
		call, ok := n.(*ast.MethodCall)
		if !ok || app != "" || call.Args == nil || len(call.Args.Args) < 2 {
			return app == ""
		}
		if name, ok := call.Name.(*ast.IdentifierExpr); !ok || !token.EqualFold(name.Text(src), "registerResources") {
			return true
		}
		app, _ = ast.StringValue(call.Args.Args[0].Value, src)
		driver, _ = ast.StringValue(call.Args.Args[1].Value, src)
		return false
	})
	return app, driver
}

// treeReader follows a Configuration's tree builder chains: which node each
// call is on, to find the default value of resources.<name>.classes.<key>
// and of the driver.
type treeReader struct {
	src       string
	file      *parser.FileNode
	lines     ast.Lines
	resources map[string]*Resource
	order     []string
	driver    string
}

// builderAt is where a chain is: on a node (its path) or on the children of
// one.
type builderAt struct {
	path     []string
	children bool
	// at is where the last node's name is written.
	at []textpos.Position
}

// chain follows one builder chain from its receiver, which is taken as the
// root: Sylius bundles build `resources` in a method given the root node.
func (r *treeReader) chain(outer *ast.MethodCall) {
	var calls []*ast.MethodCall
	for e := ast.Expr(outer); ; {
		call, ok := e.(*ast.MethodCall)
		if !ok {
			break
		}
		calls = append(calls, call)
		e = call.Object
	}
	cur := builderAt{}
	for i := len(calls) - 1; i >= 0; i-- {
		call := calls[i]
		name, ok := call.Name.(*ast.IdentifierExpr)
		if !ok {
			return
		}
		var args []*ast.Arg
		if call.Args != nil {
			args = call.Args.Args
		}
		switch method := token.FoldName(name.Text(r.src)); {
		case method == "children":
			cur.children = true
		case method == "end":
			if cur.children {
				cur.children = false
			} else if n := len(cur.path); n > 0 {
				// A node's end() is its parent's children; a prototype's
				// is the node it's the prototype of.
				cur.children = cur.path[n-1] != "*"
				cur.path = cur.path[:n-1]
				cur.at = cur.at[:n-1]
			}
		case (method == "node" || strings.HasSuffix(method, "node")) && cur.children && len(args) > 0:
			node, ok := ast.StringValue(args[0].Value, r.src)
			if !ok {
				return
			}
			line, col := r.lines.Position(args[0].Value.Bounds().Start)
			cur.path = append(append([]string(nil), cur.path...), node)
			cur.at = append(append([]textpos.Position(nil), cur.at...), textpos.Position{Line: line, Character: col + 1})
			cur.children = false
		case strings.HasSuffix(method, "prototype") && !cur.children:
			// A prototype is a node of its own, with no name, that its
			// end() closes.
			line, col := r.lines.Position(call.Name.Bounds().Start)
			cur.path = append(append([]string(nil), cur.path...), "*")
			cur.at = append(append([]textpos.Position(nil), cur.at...), textpos.Position{Line: line, Character: col})
		case method == "defaultvalue" && !cur.children && len(args) > 0:
			r.defaultValue(cur, args[0].Value)
		}
	}
}

// defaultValue records a node's default when it's a resource's class or the
// driver.
func (r *treeReader) defaultValue(at builderAt, value ast.Expr) {
	path := at.path
	if len(path) == 1 && path[0] == "driver" {
		r.driver = r.driverValue(value)
		return
	}
	i := indexOf(path, "resources")
	n := len(path)
	if i < 0 || n < i+4 || path[n-2] != "classes" {
		return
	}
	class := r.className(value)
	if class == "" {
		return
	}
	name := strings.Join(path[i+1:n-2], "_")
	res := r.resources[name]
	if res == nil {
		res = &Resource{Name: name, Path: append([]string(nil), path[i+1:n-2]...), Key: path[n-3], Classes: map[string]string{}, At: at.at[n-3]}
		r.resources[name] = res
		r.order = append(r.order, name)
	}
	res.Classes[path[n-1]] = class
}

// className is the class a default value names: `Foo::class` resolved in
// the file's namespace, or a string.
func (r *treeReader) className(value ast.Expr) string {
	if s, ok := ast.StringValue(value, r.src); ok {
		return strings.TrimPrefix(s, `\`)
	}
	fetch, ok := value.(*ast.ClassConstFetch)
	if !ok {
		return ""
	}
	name, ok := fetch.Name.(*ast.IdentifierExpr)
	class, isConst := fetch.Class.(*ast.ConstFetch)
	if !ok || !token.EqualFold(name.Text(r.src), "class") || !isConst || class.Name == nil {
		return ""
	}
	written := class.Name.Text(r.src)
	switch token.FoldName(written) {
	case "static", "self", "parent":
		return ""
	}
	line, col := r.lines.Position(class.Name.Start)
	return r.file.NamespaceAt(line, col).ResolveClassName(written)
}

// driverValue is a driver default: a string, or ResourceBundle's
// DRIVER_DOCTRINE_ORM constant.
func (r *treeReader) driverValue(value ast.Expr) string {
	if s, ok := ast.StringValue(value, r.src); ok {
		return s
	}
	if fetch, ok := value.(*ast.ClassConstFetch); ok && strings.EqualFold(fetch.Name.Bounds().Text(r.src), "DRIVER_DOCTRINE_ORM") {
		return DriverDoctrineORM
	}
	return ""
}

func indexOf(path []string, s string) int {
	for i, p := range path {
		if p == s {
			return i
		}
	}
	return -1
}

// ParseResourceYAML reads the resources a YAML configuration file
// configures: under each top-level key (or a `when@<env>` block's), its
// `driver` and the `classes` of every resource below `resources`, nested
// ones named by joining their keys (promotion: translation: →
// promotion_translation). Only block mappings and one-line flow mappings
// are read.
func ParseResourceYAML(content string) []ResourceConfig {
	var configs []ResourceConfig
	byKey := map[string]int{}
	config := func(alias, env string) *ResourceConfig {
		key := env + "|" + alias
		i, ok := byKey[key]
		if !ok {
			i = len(configs)
			byKey[key] = i
			configs = append(configs, ResourceConfig{Alias: alias, Env: env})
		}
		return &configs[i]
	}
	resources := map[string]map[string]int{}
	walkYAMLMappings(content, func(path []yamlKey, value string) {
		env := ""
		if e, ok := strings.CutPrefix(path[0].name, "when@"); ok {
			env, path = e, path[1:]
		}
		if len(path) == 2 && path[1].name == "driver" && value != "" {
			config(path[0].name, env).Driver = value
			return
		}
		n := len(path)
		if n < 5 || path[1].name != "resources" || path[n-2].name != "classes" || value == "" {
			return
		}
		c := config(path[0].name, env)
		names := make([]string, 0, n-4)
		for _, k := range path[2 : n-2] {
			names = append(names, k.name)
		}
		name := strings.Join(names, "_")
		key := env + "|" + path[0].name
		if resources[key] == nil {
			resources[key] = map[string]int{}
		}
		i, ok := resources[key][name]
		if !ok {
			i = len(c.Resources)
			resources[key][name] = i
			c.Resources = append(c.Resources, Resource{Name: name, Path: names, Key: path[n-3].name, Classes: map[string]string{}, At: path[n-3].at})
		}
		c.Resources[i].Classes[path[n-1].name] = value
	})
	out := configs[:0]
	for _, c := range configs {
		if c.Driver != "" || len(c.Resources) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// yamlKey is a mapping key and where it's written.
type yamlKey struct {
	name string
	at   textpos.Position
}

// walkYAMLMappings calls visit for every scalar value of a block mapping,
// and every value of a one-line flow mapping, with the keys leading to it.
// Sequences and block scalars are skipped.
func walkYAMLMappings(content string, visit func(path []yamlKey, value string)) {
	type open struct {
		indent int
		key    yamlKey
	}
	var stack []open
	skipDeeperThan := -1
	for lineNo, line := range strings.Split(content, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := leadingYAMLIndent(line)
		if skipDeeperThan >= 0 {
			if indent > skipDeeperThan {
				continue
			}
			skipDeeperThan = -1
		}
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		if strings.HasPrefix(trimmed, "-") {
			skipDeeperThan = indent
			continue
		}
		key, value, ok := splitYAMLKeyValue(trimmed)
		if !ok {
			continue
		}
		key = trimYAMLScalar(key)
		if i := findYAMLInlineComment(value); i >= 0 {
			value = strings.TrimSpace(value[:i])
		}
		k := yamlKey{name: key, at: textpos.Position{Line: lineNo, Character: indent}}
		path := make([]yamlKey, 0, len(stack)+1)
		for _, o := range stack {
			path = append(path, o.key)
		}
		path = append(path, k)
		switch {
		case value == "":
			stack = append(stack, open{indent: indent, key: k})
		case value == "|" || value == ">" || strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">"):
			skipDeeperThan = indent
		case strings.HasPrefix(value, "{") && strings.HasSuffix(value, "}"):
			for _, entry := range strings.Split(value[1:len(value)-1], ",") {
				if k2, v2, ok := splitYAMLKeyValue(strings.TrimSpace(entry)); ok {
					inner := append(append([]yamlKey(nil), path...), yamlKey{name: trimYAMLScalar(k2), at: k.at})
					visit(inner, trimYAMLScalar(v2))
				}
			}
		default:
			visit(path, trimYAMLScalar(value))
		}
	}
}
