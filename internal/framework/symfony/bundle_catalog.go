package symfony

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// BundleCatalog holds what the bundles an app enables bring with them: where
// each bundle lives, the routes of the routing files the app imports from
// them (`@SyliusShopBundle/Resources/config/routing.yml`) and the keys of
// their translation catalogues. Bundles live in vendor/, which doesn't change
// while the server runs, so the catalog is built once the workspace is
// indexed, off any request path, and requests only look things up in it.
// It also keeps the app's routes between requests (DiscoverRoutes), until
// the index or a route file changes. It is safe for concurrent use and
// nil-safe.
type BundleCatalog struct {
	mu    sync.RWMutex
	scans symbols.FileScans
	data  bundleData
	// routeEpoch counts the changes the index generation doesn't see: a
	// Scan, and route files that aren't PHP (RouteFilesChanged).
	routeEpoch atomic.Uint64
	routes     routeCache
}

// routeCache is the app's routes as DiscoverRoutes last found them, at an
// index generation and route epoch.
type routeCache struct {
	mu         sync.Mutex
	valid      bool
	generation uint64
	epoch      uint64
	routes     []Route
}

type bundleData struct {
	// dirs maps a bundle's name (its class's short name) to the folder of
	// its class.
	dirs map[string]string
	// routes holds the routes each bundle routing file or controller folder
	// defines, its own imports expanded, keyed by its cleaned path.
	routes map[string][]Route
	// translations are the bundles' translation keys, one per key and
	// domain, sorted by key; byKey finds one by key and domain.
	translations []TranslationEntry
	byKey        map[string]int
}

// NewBundleCatalog returns an empty catalog.
func NewBundleCatalog() *BundleCatalog {
	return &BundleCatalog{}
}

// Scan rebuilds the catalog for the Symfony app at root from the bundles its
// config/bundles.php enables whose class is indexed. It reads the bundles'
// files, so it runs in the background. Of two scans at once, the one that
// began last counts: config/bundles.php may have changed since the other.
func (c *BundleCatalog) Scan(root string, index *symbols.Index) {
	if c == nil || index == nil {
		return
	}
	scan := c.scans.Begin(&c.mu)
	defer c.scans.End(&c.mu, scan)
	c.finishScan(scan, readBundles(root, index))
}

func (c *BundleCatalog) finishScan(scan *symbols.FileScan, data bundleData) {
	c.scans.Finish(&c.mu, scan, nil, func() { c.data = data })
	c.routeEpoch.Add(1)
}

func readBundles(root string, index *symbols.Index) bundleData {
	data := bundleData{dirs: bundleDirsOf(root, index)}
	if len(data.dirs) > 0 {
		loader := newRouteLoader(index, data.bundleDir, nil)
		loader.record = make(map[string][]Route)
		loader.root = root
		loader.packages = symbols.NewVendorDir(root, composer.VendorDir(root))
		loader.appRoutes(root)
		data.routes = loader.record
		data.translations, data.byKey = bundleTranslations(data.dirs)
	}
	return data
}

// RouteFilesChanged drops the routes kept between requests when paths,
// created, changed or deleted, may be route config files: YAML, XML or
// anything under a config/ folder. PHP controllers are seen through the
// index's generation.
func (c *BundleCatalog) RouteFilesChanged(paths []string) {
	if c == nil {
		return
	}
	for _, path := range paths {
		slashed := filepath.ToSlash(path)
		if isRouteConfigFile(path) && !strings.EqualFold(filepath.Ext(path), ".php") || strings.Contains(slashed, "/config/") {
			c.routeEpoch.Add(1)
			return
		}
	}
}

// cachedRoutes returns the routes kept for the index at generation, if
// nothing they're read from changed since. The slice is read-only.
func (c *BundleCatalog) cachedRoutes(generation uint64) ([]Route, bool) {
	if c == nil {
		return nil, false
	}
	c.routes.mu.Lock()
	defer c.routes.mu.Unlock()
	if !c.routes.valid || c.routes.generation != generation || c.routes.epoch != c.routeEpoch.Load() {
		return nil, false
	}
	return c.routes.routes, true
}

// keepRoutes keeps routes found at generation and epoch, read before they
// were worked out, so a change meanwhile isn't hidden.
func (c *BundleCatalog) keepRoutes(generation, epoch uint64, routes []Route) {
	if c == nil {
		return
	}
	c.routes.mu.Lock()
	defer c.routes.mu.Unlock()
	c.routes.valid, c.routes.generation, c.routes.epoch, c.routes.routes = true, generation, epoch, routes
}

func bundleDirsOf(root string, index *symbols.Index) map[string]string {
	bundles := Bundles(root, index.GrammarOf)
	if len(bundles) == 0 {
		return nil
	}
	dirs := make(map[string]string, len(bundles))
	for _, b := range bundles {
		sym := index.Lookup(b.Class)
		if sym == nil || !sym.Kind.IsClassLike() {
			continue
		}
		path, err := symbols.URIToPath(sym.URI)
		if err != nil {
			continue
		}
		dirs[b.Class[strings.LastIndexByte(b.Class, '\\')+1:]] = filepath.Dir(path)
	}
	return dirs
}

func (d bundleData) bundleDir(name string) (string, bool) {
	dir, ok := d.dirs[name]
	return dir, ok
}

// bundleDir is the folder of the class of the bundle named name.
func (c *BundleCatalog) bundleDir(name string) (string, bool) {
	if c == nil {
		return "", false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.data.bundleDir(name)
}

// routesOf returns the routes the bundle file or folder at path defines, as
// the last Scan read them. The slice is read-only.
func (c *BundleCatalog) routesOf(path string) ([]Route, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	routes, ok := c.data.routes[path]
	return routes, ok
}

// Translations returns the bundles' translation keys, one per key and domain,
// sorted by key. The slice is read-only.
func (c *BundleCatalog) Translations() []TranslationEntry {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.data.translations
}

// Translation finds a bundle's translation of key, in domain when it isn't
// empty.
func (c *BundleCatalog) Translation(key, domain string) (TranslationEntry, bool) {
	if c == nil {
		return TranslationEntry{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if domain != "" {
		i, ok := c.data.byKey[key+"\x00"+domain]
		if !ok {
			return TranslationEntry{}, false
		}
		return c.data.translations[i], true
	}
	entries := c.data.translations
	i, _ := slices.BinarySearchFunc(entries, key, func(e TranslationEntry, key string) int { return strings.Compare(e.Key, key) })
	if i < len(entries) && entries[i].Key == key {
		return entries[i], true
	}
	return TranslationEntry{}, false
}

// resolveBundlePath turns `@SomeBundle/path` into a file path, relative to the
// bundle's class folder or, for a bundle whose class is in src/ (laid out as
// Symfony recommends since 5), to the folder above src/.
func resolveBundlePath(resource string, bundleDir func(string) (string, bool)) (string, bool) {
	rest, ok := strings.CutPrefix(resource, "@")
	if !ok || bundleDir == nil {
		return "", false
	}
	name, rel, _ := strings.Cut(rest, "/")
	dir, ok := bundleDir(name)
	if !ok {
		return "", false
	}
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if _, err := os.Stat(path); err != nil && filepath.Base(dir) == "src" {
		path = filepath.Join(filepath.Dir(dir), filepath.FromSlash(rel))
	}
	return filepath.Clean(path), true
}

// bundleTranslationDirs are where a bundle whose class is in dir keeps its
// translation catalogues.
func bundleTranslationDirs(dir string) []string {
	dirs := []string{filepath.Join(dir, "Resources", "translations"), filepath.Join(dir, "translations")}
	if filepath.Base(dir) == "src" {
		dirs = append(dirs, filepath.Join(filepath.Dir(dir), "translations"))
	}
	return dirs
}

// bundleTranslations reads the bundles' translation catalogues. A bundle
// ships each domain in many locales; only the English one is read where
// there is one, as the resolver prefers it anyway, so the catalog stays
// small. A domain with no English catalogue is read in every locale.
func bundleTranslations(bundleDirs map[string]string) ([]TranslationEntry, map[string]int) {
	var entries []TranslationEntry
	seen := make(map[string]bool)
	for _, bundle := range bundleDirs {
		for _, dir := range bundleTranslationDirs(bundle) {
			if seen[dir] {
				continue
			}
			seen[dir] = true
			entries = append(entries, catalogueEntries(dir, true)...)
		}
	}
	entries = uniqueTranslations(entries)
	byKey := make(map[string]int, len(entries))
	for i, e := range entries {
		byKey[e.Key+"\x00"+e.Domain] = i
	}
	return entries, byKey
}

// catalogueEntries reads the translation files in dir. With englishOnly, a
// domain that has an English catalogue is read from it alone.
func catalogueEntries(dir string, englishOnly bool) []TranslationEntry {
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []string
	english := make(map[string]bool)
	for _, de := range dirEntries {
		if de.IsDir() {
			continue
		}
		switch strings.ToLower(filepath.Ext(de.Name())) {
		case ".yaml", ".yml", ".php", ".xlf", ".xliff":
		default:
			continue
		}
		files = append(files, de.Name())
		if domain, locale := parseSymfonyTranslationFilename(de.Name()); locale == "en" {
			english[domain] = true
		}
	}
	var entries []TranslationEntry
	for _, name := range files {
		if englishOnly {
			if domain, locale := parseSymfonyTranslationFilename(name); english[domain] && locale != "en" {
				continue
			}
		}
		path := filepath.Join(dir, name)
		switch strings.ToLower(filepath.Ext(name)) {
		case ".yaml", ".yml":
			entries = append(entries, discoverYAMLTranslationEntries(path)...)
		case ".php":
			entries = append(entries, discoverPHPTranslationEntries(path)...)
		case ".xlf", ".xliff":
			entries = append(entries, discoverXLIFFTranslationEntries(path)...)
		}
	}
	return entries
}
