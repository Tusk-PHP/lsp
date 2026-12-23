package symfony

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

// routeLoader reads route config files the way Symfony's loaders do,
// following their imports: relative paths, globs and `@SomeBundle/...`
// paths. A file's routes are returned without the prefixes of the import
// that reached it; the import applies them.
type routeLoader struct {
	index     *symbols.Index
	bundleDir func(name string) (string, bool)
	// bundles holds the routes of bundle files already read by a Scan.
	bundles *BundleCatalog
	// record, while a BundleCatalog scans, collects the routes of each file
	// or folder read from the app's vendor folder, vendorDir.
	record    map[string][]Route
	vendorDir string
	memo      map[string][]Route
	loading   map[string]bool
}

func newRouteLoader(index *symbols.Index, bundleDir func(string) (string, bool), bundles *BundleCatalog) *routeLoader {
	return &routeLoader{index: index, bundleDir: bundleDir, bundles: bundles, memo: make(map[string][]Route), loading: make(map[string]bool)}
}

func discoverConfigRoutes(index *symbols.Index, bundles *BundleCatalog) []Route {
	loader := newRouteLoader(index, bundles.bundleDir, bundles)
	var routes []Route
	for _, root := range discoverSymfonyRoots(index) {
		routes = append(routes, loader.appRoutes(root)...)
	}
	return routes
}

var routeConfigExts = []string{".yaml", ".yml", ".xml", ".php"}

// appRoutes reads the route files a Symfony app's kernel imports:
// config/routes.*, config/routes/* and config/routes/<env>/*.
func (l *routeLoader) appRoutes(root string) []Route {
	configDir := filepath.Join(root, "config")
	var paths []string
	for _, ext := range routeConfigExts {
		paths = append(paths, filepath.Join(configDir, "routes"+ext))
	}
	routesDir := filepath.Join(configDir, "routes")
	paths = append(paths, routeConfigFilesIn(routesDir)...)
	if entries, err := os.ReadDir(routesDir); err == nil {
		for _, de := range entries {
			if de.IsDir() {
				paths = append(paths, routeConfigFilesIn(filepath.Join(routesDir, de.Name()))...)
			}
		}
	}
	var routes []Route
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			routes = append(routes, l.file(path)...)
		}
	}
	return routes
}

// RouteWatchGlobs are the app's route config files appRoutes reads, for
// the editor to report changes to (PHP files are watched anyway).
func RouteWatchGlobs() []string {
	var globs []string
	for _, ext := range routeConfigExts {
		if ext != ".php" {
			globs = append(globs, "**/config/routes"+ext, "**/config/routes/*"+ext, "**/config/routes/*/*"+ext)
		}
	}
	return globs
}

func routeConfigFilesIn(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var paths []string
	for _, de := range entries {
		if !de.IsDir() && isRouteConfigFile(de.Name()) {
			paths = append(paths, filepath.Join(dir, de.Name()))
		}
	}
	return paths
}

func isRouteConfigFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, e := range routeConfigExts {
		if ext == e {
			return true
		}
	}
	return false
}

// file returns the routes the config file, controller file or controller
// folder at path defines.
func (l *routeLoader) file(path string) []Route {
	path = filepath.Clean(path)
	if routes, ok := l.memo[path]; ok {
		return routes
	}
	if routes, ok := l.bundles.routesOf(path); ok {
		return routes
	}
	if l.loading[path] {
		return nil
	}
	l.loading[path] = true
	routes := l.read(path)
	delete(l.loading, path)
	l.memo[path] = routes
	if l.record != nil && l.inVendor(path) {
		l.record[path] = routes
	}
	return routes
}

// inVendor reports whether path is inside the app's vendor folder.
func (l *routeLoader) inVendor(path string) bool {
	rel, err := filepath.Rel(l.vendorDir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (l *routeLoader) read(path string) []Route {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	if info.IsDir() {
		return l.attributeDir(path)
	}
	content, err := textpos.ReadText(path)
	if err != nil {
		return nil
	}
	var entries []routeConfigEntry
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
		entries = parseYAMLRouteConfig(path, content)
	case ".xml":
		entries = parseXMLRouteConfig(path, content)
	case ".php":
		var isConfig bool
		if entries, isConfig = l.parsePHPRouteConfig(path, content); !isConfig {
			return l.attributeFile(path, content)
		}
	default:
		return nil
	}
	return l.expand(path, entries)
}

func (l *routeLoader) expand(path string, entries []routeConfigEntry) []Route {
	var routes []Route
	baseDir := filepath.Dir(path)
	for _, entry := range entries {
		if !entry.IsImport {
			routes = append(routes, Route{Name: entry.Name, Path: entry.Path, URI: entry.URI, NameRange: entry.DeclRange, DeclRange: entry.DeclRange})
			continue
		}
		for _, route := range l.resource(baseDir, entry.Resource, entry.Type) {
			route.Name = entry.NamePrefix + route.Name
			route.Path = joinRoutePath(entry.Prefix, route.Path)
			routes = append(routes, route)
		}
	}
	return routes
}

// resource reads what an import names, relative to baseDir.
func (l *routeLoader) resource(baseDir, resource, resourceType string) []Route {
	if resource == "" || symbols.OnOtherMachine(resource, filepath.Dir(l.vendorDir)) {
		return nil
	}
	var path string
	switch {
	case strings.HasPrefix(resource, "@"):
		p, ok := resolveBundlePath(resource, l.bundleDir)
		if !ok {
			return nil
		}
		path = p
	case filepath.IsAbs(resource):
		path = filepath.Clean(resource)
	default:
		path = filepath.Join(baseDir, filepath.FromSlash(resource))
	}
	if strings.ContainsAny(path, "*?[") {
		matches, _ := filepath.Glob(path)
		var routes []Route
		for _, match := range matches {
			routes = append(routes, l.resourcePath(match, resourceType)...)
		}
		return routes
	}
	return l.resourcePath(path, resourceType)
}

func (l *routeLoader) resourcePath(path, resourceType string) []Route {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	attribute := resourceType == "" || resourceType == "attribute" || resourceType == "annotation"
	if info.IsDir() || strings.EqualFold(filepath.Ext(path), ".php") {
		if !attribute {
			return nil
		}
	} else if !isRouteConfigFile(path) {
		return nil
	}
	return l.file(path)
}

func (l *routeLoader) attributeDir(root string) []Route {
	var routes []Route
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".php" {
			return nil
		}
		if content, err := textpos.ReadText(path); err == nil {
			routes = append(routes, l.attributeFile(path, content)...)
		}
		return nil
	})
	return routes
}

func (l *routeLoader) attributeFile(path, content string) []Route {
	uri := path
	if abs, err := filepath.Abs(path); err == nil {
		uri = symbols.PathToURI(abs)
	}
	return discoverRoutesInFile(uri, content, l.index.GrammarOf(uri))
}

// parsePHPRouteConfig reads a PHP routing file, one that returns a closure
// taking a RoutingConfigurator: its `$routes->add('name', '/path')` routes
// and `$routes->import('resource', 'type')` imports with their
// `->prefix()` and `->namePrefix()`. isConfig is false for any other PHP
// file, such as a controller.
func (l *routeLoader) parsePHPRouteConfig(path, source string) (entries []routeConfigEntry, isConfig bool) {
	uri := symbols.PathToURI(path)
	tree := parser.ParseTreeIn(source, l.index.GrammarOf(uri))
	if !returnsClosure(tree.Stmts) {
		return nil, false
	}
	reader := routeReader{src: source, lines: ast.NewLines(source)}
	inner := make(map[*ast.MethodCall]bool)
	ast.Walk(tree, func(n ast.Node) bool {
		if call, ok := n.(*ast.MethodCall); ok {
			if object, ok := call.Object.(*ast.MethodCall); ok {
				inner[object] = true
			}
		}
		return true
	})
	ast.Walk(tree, func(n ast.Node) bool {
		call, ok := n.(*ast.MethodCall)
		if !ok || inner[call] {
			return true
		}
		if entry, ok := reader.routeConfigCall(call, uri); ok {
			entries = append(entries, entry)
		}
		return true
	})
	return entries, true
}

// routeConfigCall reads one chain of configurator calls, such as
// `$routes->import('@Bundle/routes.yaml')->prefix('/admin')`.
func (r routeReader) routeConfigCall(outer *ast.MethodCall, uri string) (routeConfigEntry, bool) {
	var chain []*ast.MethodCall
	for call := outer; call != nil; {
		chain = append(chain, call)
		next, ok := call.Object.(*ast.MethodCall)
		if !ok {
			break
		}
		call = next
	}
	entry := routeConfigEntry{URI: uri}
	found := false
	for i := len(chain) - 1; i >= 0; i-- {
		call := chain[i]
		name, ok := call.Name.(*ast.IdentifierExpr)
		if !ok {
			continue
		}
		switch strings.ToLower(name.Text(r.src)) {
		case "add":
			nameExpr, ok := r.stringArgument(call.Args, "name", 0)
			if !ok {
				return routeConfigEntry{}, false
			}
			entry.Name, _ = ast.StringValue(nameExpr, r.src)
			entry.DeclRange = r.stringRange(nameExpr)
			if pathExpr, ok := r.stringArgument(call.Args, "path", 1); ok {
				entry.Path, _ = ast.StringValue(pathExpr, r.src)
			}
			found = entry.Name != ""
		case "import":
			resource, ok := r.stringArgument(call.Args, "resource", 0)
			if !ok {
				return routeConfigEntry{}, false
			}
			entry.IsImport = true
			entry.Resource, _ = ast.StringValue(resource, r.src)
			entry.DeclRange = r.stringRange(resource)
			if typ, ok := r.stringArgument(call.Args, "type", 1); ok {
				entry.Type, _ = ast.StringValue(typ, r.src)
			}
			found = entry.Resource != ""
		case "prefix":
			if prefix, ok := r.stringArgument(call.Args, "prefix", 0); ok && entry.IsImport {
				entry.Prefix, _ = ast.StringValue(prefix, r.src)
			}
		case "nameprefix":
			if prefix, ok := r.stringArgument(call.Args, "namePrefix", 0); ok && entry.IsImport {
				entry.NamePrefix, _ = ast.StringValue(prefix, r.src)
			}
		}
	}
	return entry, found
}

// stringRange is the range of a string literal's text, inside its quotes.
func (r routeReader) stringRange(e ast.Expr) textpos.Range {
	span := e.Bounds()
	if span.End-span.Start >= 2 {
		span.Start++
		span.End--
	}
	return r.rangeOf(span)
}

func returnsClosure(stmts []ast.Stmt) bool {
	for _, stmt := range stmts {
		switch stmt := stmt.(type) {
		case *ast.Namespace:
			if returnsClosure(stmt.Stmts) {
				return true
			}
		case *ast.Return:
			switch stmt.Value.(type) {
			case *ast.Closure, *ast.ArrowFunction:
				return true
			}
			return false
		}
	}
	return false
}
