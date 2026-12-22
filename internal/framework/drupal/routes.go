package drupal

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// routeAttributeFQN is the attribute that declares a route on a controller or
// form, since Drupal 11.4. Drupal's own Route extends it.
const routeAttributeFQN = `Symfony\Component\Routing\Attribute\Route`

// routeAdderFQNs are what the classes that add routes in code are below: a
// route subscriber, and the class that makes an entity type's routes.
var routeAdderFQNs = []string{`Drupal\Core\Routing\RouteSubscriberBase`, `Drupal\Core\Entity\Routing\EntityRouteProviderInterface`}

// Route is a route by its name. URI and Range are where it's declared: its
// key in a routing file, the method or form an attribute is on, the name
// where code adds it, or the entity type whose link it is. Path is "" when
// the declaration doesn't tell it.
type Route struct {
	Name  string
	Path  string
	URI   string
	Range textpos.Range
}

// Routes knows the routes a Drupal project declares:
//
//   - in an extension's <name>.routing.yml;
//   - with #[Route] on a controller's method or a form;
//   - by a literal name in code, in a class route_callbacks names, a route
//     subscriber or an entity type's route provider;
//   - for the links of an entity type, entity.<type>.<link>, the name
//     Drupal's toUrl() gives them.
//
// Names made while the site runs, such as those of views, aren't known.
type Routes struct {
	plugins *Plugins
	// reading is held while routing files are read, so that what was read
	// last is kept.
	reading sync.Mutex

	mu    sync.RWMutex
	scans symbols.FileScans
	// root is the URI of the project's folder.
	root   string
	files  map[string][]Route
	byName map[string][]Route
	// callbacks holds the classes each routing file's route_callbacks name.
	callbacks map[string][]string
}

// NewRoutes returns an empty index of routes. plugins tells the entity
// types.
func NewRoutes(plugins *Plugins) *Routes {
	return &Routes{plugins: plugins, files: make(map[string][]Route), byName: make(map[string][]Route), callbacks: make(map[string][]string)}
}

// RoutesWatchGlobs are the file watcher globs for the files routes are
// declared in, besides PHP. An .info.yml makes a folder an extension.
func RoutesWatchGlobs() []string {
	return []string{"**/*" + routingSuffix, "**/*" + infoSuffix}
}

// Scan reads the routes of the project at root, whose classes are indexed. A
// file UpdateFile was called for meanwhile stays current.
func (rs *Routes) Scan(root string, index *symbols.Index) {
	if rs == nil {
		return
	}
	rs.reading.Lock()
	defer rs.reading.Unlock()
	scan := rs.scans.Begin(&rs.mu)
	defer rs.scans.End(&rs.mu, scan)
	rs.finishScan(scan, discoverRoutes(root, index, rs.plugins), index)
}

func (rs *Routes) finishScan(scan *symbols.FileScan, found *Routes, index *symbols.Index) {
	rs.scans.Finish(&rs.mu, scan, func(uri, _ string) { found.UpdateFile(index, uri) }, func() {
		rs.root, rs.files, rs.byName, rs.callbacks = found.root, found.files, found.byName, found.callbacks
	})
}

func discoverRoutes(root string, index *symbols.Index, plugins *Plugins) *Routes {
	found := NewRoutes(plugins)
	found.root = symbols.PathToURI(filepath.Clean(root))
	adders := make(map[string]bool)
	for _, path := range routingFiles(root) {
		uri := symbols.PathToURI(path)
		routes, callbacks := readRoutingFile(path)
		found.setLocked(uri, routes)
		if len(callbacks) > 0 {
			found.callbacks[uri] = callbacks
			for _, class := range callbacks {
				adders[class] = true
			}
		}
	}
	for _, base := range routeAdderFQNs {
		for _, class := range index.Implementations(base) {
			adders[token.FoldName(class)] = true
		}
	}
	for _, uri := range index.GetAllFileURIs() {
		found.setLocked(uri, found.routesInCode(index, uri, func(class string) bool { return adders[token.FoldName(class)] }))
	}
	return found
}

// UpdateFile reads again what the PHP file uri declares after it was
// re-indexed, or forgets it when it was removed.
func (rs *Routes) UpdateFile(index *symbols.Index, uri string) {
	if rs == nil {
		return
	}
	routes := rs.routesInCode(index, uri, func(class string) bool {
		return rs.isCallback(class) || slices.ContainsFunc(routeAdderFQNs, func(base string) bool { return index.IsSubtypeOf(class, base) })
	})
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.scans.Updated(uri, "")
	rs.setLocked(uri, routes)
}

func (rs *Routes) isCallback(class string) bool {
	class = token.FoldName(class)
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	for _, classes := range rs.callbacks {
		if slices.Contains(classes, class) {
			return true
		}
	}
	return false
}

// FilesChanged reads the routing files among paths again, those a changed
// .info.yml makes an extension's, and those in a folder that is gone.
func (rs *Routes) FilesChanged(index *symbols.Index, paths []string) {
	if rs == nil {
		return
	}
	rs.reading.Lock()
	defer rs.reading.Unlock()
	changed := make(map[string]bool)
	for _, path := range paths {
		path = filepath.Clean(path)
		switch {
		case strings.HasSuffix(path, routingSuffix):
			changed[path] = true
		case strings.HasSuffix(path, infoSuffix):
			changed[strings.TrimSuffix(path, infoSuffix)+routingSuffix] = true
		case filepath.Ext(path) == "":
			for _, known := range rs.routingFilesUnder(path) {
				changed[known] = true
			}
		}
	}
	for path := range changed {
		var routes []Route
		var callbacks []string
		if !rs.inTests(symbols.PathToURI(path)) && isRoutingFile(path) {
			routes, callbacks = readRoutingFile(path)
		}
		uri := symbols.PathToURI(path)
		rs.mu.Lock()
		rs.setLocked(uri, routes)
		touched := append(slices.Clone(rs.callbacks[uri]), callbacks...)
		if len(callbacks) > 0 {
			rs.callbacks[uri] = callbacks
		} else {
			delete(rs.callbacks, uri)
		}
		rs.mu.Unlock()
		for _, class := range touched {
			if sym := index.LookupFold(class, nil); sym != nil {
				rs.UpdateFile(index, sym.URI)
			}
		}
	}
}

func (rs *Routes) routingFilesUnder(dir string) []string {
	prefix := symbols.PathToURI(dir) + "/"
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	var paths []string
	for uri := range rs.files {
		if strings.HasPrefix(uri, prefix) && strings.HasSuffix(uri, routingSuffix) {
			if path, err := symbols.URIToPath(uri); err == nil {
				paths = append(paths, path)
			}
		}
	}
	return paths
}

// setLocked replaces the routes of a file.
func (rs *Routes) setLocked(uri string, routes []Route) {
	for _, route := range rs.files[uri] {
		// A new slice: Find reads the old one without the lock.
		rest := slices.DeleteFunc(slices.Clone(rs.byName[route.Name]), func(other Route) bool { return other.URI == uri })
		if len(rest) == 0 {
			delete(rs.byName, route.Name)
		} else {
			rs.byName[route.Name] = rest
		}
	}
	if len(routes) == 0 {
		delete(rs.files, uri)
		return
	}
	for i := range routes {
		routes[i].URI = uri
		rs.byName[routes[i].Name] = append(slices.Clip(rs.byName[routes[i].Name]), routes[i])
	}
	rs.files[uri] = routes
}

// Find returns the route named name. One declared in several places is the
// one in YAML.
func (rs *Routes) Find(index *symbols.Index, name string) (Route, bool) {
	if rs == nil {
		return Route{}, false
	}
	rs.mu.RLock()
	declared := rs.byName[name]
	rs.mu.RUnlock()
	if len(declared) > 0 {
		return slices.MinFunc(declared, compareRoutes), true
	}
	rest, isEntity := strings.CutPrefix(name, entityRoutePrefix)
	typ, link, _ := strings.Cut(rest, ".")
	if !isEntity {
		return Route{}, false
	}
	plugin, ok := rs.plugins.Find(index, EntityTypes, typ)
	if !ok || !slices.Contains(plugin.links, link) {
		return Route{}, false
	}
	return linkRoute(index, plugin, link), true
}

// compareRoutes orders routes by name, and those of one name by which is
// more likely meant: declared in YAML, then the first in file order.
func compareRoutes(a, b Route) int {
	return cmp.Or(strings.Compare(a.Name, b.Name), compareBool(!strings.HasSuffix(a.URI, routingSuffix), !strings.HasSuffix(b.URI, routingSuffix)),
		strings.Compare(a.URI, b.URI), cmp.Compare(a.Range.Start.Line, b.Range.Start.Line))
}

func linkRoute(index *symbols.Index, plugin Plugin, link string) Route {
	route := Route{Name: entityRoutePrefix + plugin.ID + "." + link, URI: plugin.URI}
	if class := index.Lookup(plugin.Class); class != nil {
		route.Range = class.Range
	}
	return route
}

// StartingWith lists the routes whose names start with partial, whatever
// its case, one for each name, in order. uri is the file they're for.
func (rs *Routes) StartingWith(index *symbols.Index, partial, uri string) []Route {
	if rs == nil {
		return nil
	}
	matches := func(name string) bool {
		return len(name) >= len(partial) && strings.EqualFold(name[:len(partial)], partial) // not a PHP name
	}
	var found []Route
	rs.mu.RLock()
	for name, declared := range rs.byName {
		if matches(name) {
			found = append(found, slices.MinFunc(declared, compareRoutes))
		}
	}
	rs.mu.RUnlock()
	if common := min(len(partial), len(entityRoutePrefix)); strings.EqualFold(partial[:common], entityRoutePrefix[:common]) { // not a PHP name
		typ, _, _ := strings.Cut(partial[common:], ".")
		for _, plugin := range rs.plugins.StartingWith(index, EntityTypes, typ, uri) {
			for _, link := range plugin.links {
				if route := linkRoute(index, plugin, link); matches(route.Name) {
					found = append(found, route)
				}
			}
		}
	}
	// Stable: a declared route comes before an entity type's link.
	slices.SortStableFunc(found, func(a, b Route) int { return strings.Compare(a.Name, b.Name) })
	return slices.CompactFunc(found, func(a, b Route) bool { return a.Name == b.Name })
}

// readRoutingFile reads a routing file's routes and the folded names of the
// classes its route_callbacks name.
func readRoutingFile(path string) (routes []Route, classes []string) {
	source, err := textpos.ReadText(path)
	if err != nil {
		return nil, nil
	}
	routes, callbacks := readRouting(source)
	for _, callback := range callbacks {
		class, _, _ := strings.Cut(callback, ":")
		classes = append(classes, token.FoldName(strings.TrimPrefix(class, `\`)))
	}
	return routes, classes
}

// inTests reports whether uri is in a test module. Drupal finds those only
// when it runs tests.
func (rs *Routes) inTests(uri string) bool {
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	return isTestFile(strings.TrimPrefix(uri, rs.root))
}

// isRoutingFile reports whether path is the routing file of an extension.
func isRoutingFile(path string) bool {
	return isFile(path) && isFile(strings.TrimSuffix(path, routingSuffix)+infoSuffix)
}

// routesInCode reads the routes a PHP file declares, from its classes'
// attributes and, for a class adds accepts, from its code.
func (rs *Routes) routesInCode(index *symbols.Index, uri string, adds func(class string) bool) []Route {
	if rs.inTests(uri) {
		return nil
	}
	var out []Route
	adding := false
	for _, class := range index.GetFileSymbols(uri) {
		if class.Kind == symbols.KindClass {
			out = append(out, attributeRoutes(index, class)...)
			adding = adding || adds(class.FQN)
		}
	}
	if adding {
		out = append(out, addedRoutes(index, uri)...)
	}
	return out
}

// attributeRoutes reads the #[Route] attributes of a class where Drupal
// looks for them: on the methods of one in its extension's Controller
// namespace, whose own attribute gives their prefix, or on the class itself
// when it's a form or is invoked.
func attributeRoutes(index *symbols.Index, class *symbols.Symbol) []Route {
	folder, _, _ := strings.Cut(discoveryFolder(class.FQN), "/")
	if folder != "Controller" && folder != "Form" {
		return nil
	}
	own := routeAttributes(index, class)
	if folder == "Form" {
		return own
	}
	var prefix Route
	if len(own) > 0 {
		prefix = own[0]
	}
	var out []Route
	for _, method := range class.Children {
		if method.Kind != symbols.KindMethod {
			continue
		}
		for _, route := range routeAttributes(index, method) {
			route.Name, route.Path = prefix.Name+route.Name, prefix.Path+route.Path
			out = append(out, route)
		}
	}
	if len(out) == 0 && slices.ContainsFunc(class.Children, func(m *symbols.Symbol) bool {
		return m.Kind == symbols.KindMethod && token.EqualFold(m.Name, "__invoke")
	}) {
		return own
	}
	return out
}

func routeAttributes(index *symbols.Index, sym *symbols.Symbol) []Route {
	var out []Route
	for i := range sym.Attributes() {
		attr := &sym.Attributes()[i]
		if !index.IsSubtypeOf(attr.FQN, routeAttributeFQN) {
			continue
		}
		value, _ := attr.Args.Get("name", 1)
		name, ok := parser.StringLiteral(strings.TrimSpace(value))
		if !ok || name == "" {
			continue
		}
		value, _ = attr.Args.Get("path", 0)
		path, _ := parser.StringLiteral(strings.TrimSpace(value))
		out = append(out, Route{Name: name, Path: path, Range: sym.Range})
	}
	return out
}

// addedRoutes reads the routes a file's code adds by a literal name:
// $routes['name'] = new Route(…), 'name' => new Route(…) and
// $collection->add('name', …).
func addedRoutes(index *symbols.Index, uri string) []Route {
	src, tree, _ := parsedFile(index, uri)
	lines := ast.NewLines(src)
	var out []Route
	add := func(name, path ast.Expr) {
		text, ok := ast.StringValue(name, src)
		if !ok || text == "" {
			return
		}
		route := Route{Name: text}
		route.Path, _ = ast.StringValue(path, src)
		span := name.Bounds()
		route.Range.Start.Line, route.Range.Start.Character = lines.Position(span.Start + 1)
		route.Range.End.Line, route.Range.End.Character = lines.Position(span.End - 1)
		out = append(out, route)
	}
	ast.Walk(tree, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Assign:
			if fetch, ok := n.Target.(*ast.ArrayDimFetch); ok {
				if path, ok := newRoute(n.Value, src); ok {
					add(fetch.Dim, path)
				}
			}
		case *ast.ArrayItem:
			if path, ok := newRoute(n.Value, src); ok {
				add(n.Key, path)
			}
		case *ast.MethodCall:
			if n.Args != nil && len(n.Args.Args) > 1 && token.EqualFold(ast.MethodName(src, n), "add") {
				path, _ := newRoute(n.Args.Args[1].Value, src)
				add(n.Args.Args[0].Value, path)
			}
		}
		return true
	})
	return out
}

// newRoute reports whether e is new Route(…), and the path it's given.
func newRoute(e ast.Expr, src string) (path ast.Expr, ok bool) {
	created, ok := e.(*ast.New)
	if !ok || created.Class == nil || !token.EqualFold(ast.LastSegment(created.Class.Bounds().Text(src)), "Route") {
		return nil, false
	}
	if created.Args != nil && len(created.Args.Args) > 0 {
		path = created.Args.Args[0].Value
	}
	return path, true
}

// parsedFile returns an indexed file's text and what it parses to.
func parsedFile(index *symbols.Index, uri string) (string, *ast.File, *parser.FileNode) {
	src := index.GetFileSource(uri)
	tree, file, ok := index.IndexedParse(uri, src)
	if !ok {
		tree = parser.ParseTreeIn(src, index.GrammarOf(uri))
		file = parser.FileNodeOf(src, tree)
	}
	return src, tree, file
}

// insideExtensions are the folders Drupal doesn't look for extensions in,
// besides skippedDirs, so none of their files is a routing file.
var insideExtensions = append([]string{"src", "lib", "assets", "css", "images", "js", "misc", "templates", "includes", "fixtures", "Drupal"}, skippedDirs...)

// routingFiles lists the routing files of the extensions of the project at
// root.
func routingFiles(root string) []string {
	var paths []string
	walkExtensionFiles(root, insideExtensions, func(path string, d os.DirEntry) {
		if strings.HasSuffix(d.Name(), routingSuffix) && isRoutingFile(path) {
			paths = append(paths, path)
		}
	})
	return paths
}
