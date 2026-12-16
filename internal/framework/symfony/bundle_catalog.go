package symfony

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// BundleCatalog holds what the bundles an app enables bring with them: where
// each bundle lives, the routes of the routing files the app imports from
// them (`@SyliusShopBundle/Resources/config/routing.yml`) and the keys of
// their translation catalogues. Bundles live in vendor/, which doesn't change
// while the server runs, so the catalog is built once the workspace is
// indexed, off any request path, and requests only look things up in it.
// It is safe for concurrent use and nil-safe.
type BundleCatalog struct {
	mu   sync.RWMutex
	data bundleData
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
// files, so it runs in the background.
func (c *BundleCatalog) Scan(root string, index *symbols.Index) {
	if c == nil || index == nil {
		return
	}
	data := bundleData{dirs: bundleDirsOf(root, index)}
	if len(data.dirs) > 0 {
		loader := newRouteLoader(index, data.bundleDir, nil)
		loader.record = make(map[string][]Route)
		loader.appRoutes(root)
		data.routes = loader.record
		data.translations, data.byKey = bundleTranslations(data.dirs)
	}
	c.mu.Lock()
	c.data = data
	c.mu.Unlock()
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
