package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/textpos"

	"github.com/Tusk-PHP/lsp/internal/config"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

type Refresh struct {
	Paths      []string
	Profile    bool
	Config     func() (*config.Config, error)
	EditorOwns func(path string) bool
}

type Refreshed struct {
	Files         []string
	EditorOpened  []string
	Failed        []string
	Composer      bool
	Config        *config.Config
	Vendor        bool
	VendorFiles   int
	ProfileChange ProfileChange
	Profile       symbols.BuiltinProfile
	ProfileSource string
}

type ConfigError struct {
	Err error
}

func (e *ConfigError) Error() string {
	return "load the configuration to resolve the PHP version: " + e.Err.Error()
}

func (e *ConfigError) Unwrap() error {
	return e.Err
}

func (ws *Bootstrapped) ComposerStatePaths() []string {
	return append([]string{filepath.Join(ws.RootPath, indexing.ComposerManifest)}, ws.VendorStatePaths()...)
}

// VendorStatePaths are the files that change when Composer installs, updates
// or removes a package.
func (ws *Bootstrapped) VendorStatePaths() []string {
	return []string{filepath.Join(ws.RootPath, indexing.ComposerLock), ws.InstalledPackagesPath()}
}

// InstalledPackagesPath is the path of the file Composer writes once it has
// installed, updated or removed packages: a change to it indexes the Composer
// dependencies again. composer.lock is written before that, so it doesn't.
func (ws *Bootstrapped) InstalledPackagesPath() string {
	return filepath.Join(*ws.vendorDir.Load(), "composer", "installed.json")
}

func (ws *Bootstrapped) ConfigPath() string {
	return filepath.Join(ws.RootPath, config.FileName)
}

func (ws *Bootstrapped) WatchGlobs() []string {
	containerGlobs := ws.Container.WatchGlobs()
	laravelGlobs := frameworklaravel.WatchGlobs()
	exts := ws.Sources.Extensions()
	named := append(ws.ComposerStatePaths(), ws.ConfigPath())
	globs := make([]string, 0, len(exts)+len(named)+len(containerGlobs)+len(laravelGlobs))
	for _, ext := range exts {
		globs = append(globs, "**/*"+ext)
	}
	for _, path := range named {
		// A client watches the folder only: packages installed outside it
		// have no glob.
		if name, err := filepath.Rel(ws.RootPath, path); err == nil && filepath.IsLocal(name) {
			globs = append(globs, "**/"+filepath.ToSlash(name))
		}
	}
	globs = append(globs, containerGlobs...)
	if ws.SymfonyBundles != nil {
		globs = append(globs, frameworksymfony.RouteWatchGlobs()...)
		globs = append(globs, frameworksymfony.TemplateWatchGlob)
	}
	if ws.DrupalRoutes != nil {
		globs = append(globs, frameworkdrupal.RoutesWatchGlobs()...)
	}
	return append(globs, laravelGlobs...)
}

func (ws *Bootstrapped) Refresh(r Refresh) (Refreshed, error) {
	var out Refreshed
	var errs []error
	manifest := filepath.Join(ws.RootPath, indexing.ComposerManifest)
	configPath := ws.ConfigPath()
	paths := make([]string, len(r.Paths))
	profile := r.Profile
	for i, path := range r.Paths {
		paths[i] = filepath.Clean(path)
		profile = profile || paths[i] == configPath || paths[i] == manifest
	}
	if slices.Contains(paths, manifest) && ws.readVendorDir() {
		// Until Composer has run, the packages are where they were.
		_, err := os.Stat(ws.InstalledPackagesPath())
		out.Vendor = err == nil
	}
	composerState := ws.ComposerStatePaths()
	installed := ws.InstalledPackagesPath()
	if profile {
		cfg, err := r.Config()
		if err != nil {
			errs = append(errs, &ConfigError{Err: err})
			profile = false
		} else if err := ws.applyConfig(cfg, r.editorOwns, &out); err != nil {
			errs = append(errs, err)
		}
	}
	seen := make(map[string]struct{}, len(paths))
	var sources, others []string
	for _, path := range paths {
		switch {
		case path == configPath:
		case slices.Contains(composerState, path):
			out.Composer = true
			out.Vendor = out.Vendor || path == installed
		default:
			found, err := ws.sourcesAt(path)
			if err != nil {
				errs = append(errs, err)
				out.Failed = append(out.Failed, path)
			}
			for _, source := range found {
				if _, dup := seen[source]; !dup {
					seen[source] = struct{}{}
					sources = append(sources, source)
				}
			}
			if _, dup := seen[path]; !dup {
				seen[path] = struct{}{}
				others = append(others, path)
			}
		}
	}
	var castDependents []string
	for _, path := range sources {
		if r.editorOwns(path) {
			continue
		}
		uri := symbols.PathToURI(path)
		if out.Vendor && ws.IsVendorFile(uri) {
			// Indexed again below with the rest of the dependencies.
			continue
		}
		changed, dependents, err := ws.refreshFile(path, uri)
		castDependents = append(castDependents, dependents...)
		if err != nil {
			errs = append(errs, err)
			out.Failed = append(out.Failed, path)
		}
		if !changed {
			continue
		}
		out.Files = append(out.Files, uri)
		if r.editorOwns(path) {
			out.EditorOpened = append(out.EditorOpened, uri)
		}
	}
	ws.RefreshModels(notIn(castDependents, out.Files))
	ws.NamesChanged(r.Paths)
	if out.Composer {
		ws.rereadAutoload()
		ws.Index.SetClassPaths(composer.ClassPaths(ws.RootPath, ws.autoload()))
		if ws.Authorization != nil {
			ws.Authorization.ComposerChanged(ws.autoload())
		}
	}
	if out.Vendor {
		out.VendorFiles = ws.indexComposerDependenciesCached(r.editorOwns)
		ws.AnalyzeModels()
		ws.ScanSymfonyMessageHandlers()
		ws.ScanDrupalHooks()
		ws.ScanDrupalPlugins()
		ws.ScanDrupalRoutes()
		ws.ScanShopwareEntities()
		// The bundles' classes are indexed again: a new bundle's routes and
		// translations are read now.
		ws.ScanSymfonyBundles()
	}
	if profile {
		ws.refreshProfile(&out)
	}
	if err := ws.Container.Update(slices.Concat(sources, others)...); err != nil {
		errs = append(errs, err)
	}
	return out, errors.Join(errs...)
}

// NamesChanged forgets the views, translation keys, package config files,
// dotenv keys, Symfony routes and Shopware settings read, when paths,
// created, changed or deleted, can change them, and reads the app's bundles
// again when config/bundles.php changed and Drupal's routing files among paths. Refresh calls it; a transport calls
// it alone for files it learns changed without a refresh, such as a file
// the editor saved.
func (ws *Bootstrapped) NamesChanged(paths []string) {
	ws.Views.FilesChanged(paths)
	ws.Translations.FilesChanged(paths)
	ws.EnvKeys.FilesChanged(paths)
	ws.SymfonyTemplates.FilesChanged(paths)
	ws.ShopwareConfig.FilesChanged(paths)
	ws.SymfonyBundles.RouteFilesChanged(paths)
	ws.DrupalRoutes.FilesChanged(ws.Index, paths)
	bundlesFile := filepath.Join(ws.RootPath, "config", "bundles.php")
	if slices.ContainsFunc(paths, func(path string) bool { return filepath.Clean(path) == bundlesFile }) {
		ws.ScanSymfonyBundles()
	}
	vendorState := ws.VendorStatePaths()
	if slices.ContainsFunc(paths, func(path string) bool { return slices.Contains(vendorState, filepath.Clean(path)) }) {
		ws.Views.Invalidate()
		ws.SymfonyTemplates.Invalidate()
		ws.ShopwareConfig.Invalidate()
		ws.SymfonyForms.Invalidate()
		ws.ArrayKeys.InvalidateVendorConfigs()
	}
}

func (ws *Bootstrapped) applyConfig(cfg *config.Config, editorOwns func(path string) bool, out *Refreshed) error {
	next := newSettings(ws.RootPath, *ws.vendorDir.Load(), cfg)
	out.Config = cfg
	if old := ws.current.Swap(next); indexing.ScopeChanged(old.config, next.config) || old.vendorDir != next.vendorDir {
		return ws.rescope(old, next, editorOwns, out)
	}
	return nil
}

func (ws *Bootstrapped) refreshProfile(out *Refreshed) {
	cfg := ws.Config()
	timeout := time.Duration(cfg.PHPDetectTimeoutMs) * time.Millisecond
	out.Profile, out.ProfileSource = ResolveBuiltinProfileWithConfig(ws.RootPath, cfg.PHPBinary, timeout, cfg, nil)
	out.ProfileChange = ws.SetProfile(out.Profile)
}

func (r Refresh) editorOwns(path string) bool {
	return r.EditorOwns != nil && r.EditorOwns(path)
}

func (ws *Bootstrapped) sourcesAt(path string) ([]string, error) {
	if ws.Sources.Has(path) {
		if !ws.walkerReaches(path) && !ws.IsVendorFile(symbols.PathToURI(path)) {
			return nil, nil
		}
		return []string{path}, nil
	}
	if !ws.walkerReaches(path) || ws.excludedDir(path) {
		return nil, nil
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		uris := ws.Index.FilesUnder(path)
		paths := make([]string, 0, len(uris))
		for _, uri := range uris {
			if file, err := symbols.URIToPath(uri); err == nil {
				paths = append(paths, file)
			}
		}
		return paths, nil
	case err != nil:
		return nil, fmt.Errorf("look at %s: %w", path, err)
	case !info.IsDir():
		return nil, nil
	}
	var paths []string
	ws.WalkSources(path, func(source string, _ fs.FileInfo) error {
		paths = append(paths, source)
		return nil
	})
	return paths, nil
}

// refreshFile re-indexes path from disk. castDependents are as for
// IndexFile.
func (ws *Bootstrapped) refreshFile(path, uri string) (changed bool, castDependents []string, err error) {
	vendor := ws.IsVendorFile(uri)
	content, err := textpos.ReadText(path)
	if errors.Is(err, fs.ErrNotExist) {
		if !ws.Index.HasFile(uri) {
			// A startup scan may have read it before it was deleted.
			ws.forgetProjectFile(uri)
			return false, nil, nil
		}
		castDependents = ws.RemoveFile(uri)
		if !vendor {
			ws.projectFiles.Release(path)
		}
		return true, castDependents, nil
	}
	if err != nil {
		return false, nil, fmt.Errorf("re-index %s: %w", path, err)
	}
	if vendor {
		ws.Index.IndexFileWithSource(uri, content, symbols.SourceVendor)
		ws.ValidationExtensions.IndexFile(uri, content)
		ws.forgetProjectFile(uri)
		ws.WordPressHooks.IndexFile(uri, content, nil)
		ws.WordPressAssets.IndexFile(uri, content, nil)
		return true, nil, nil
	}
	if !ws.Index.HasFile(uri) && !ws.projectFiles.AdmitCreated(path) {
		ws.ValidationExtensions.SetTruncated(true)
		return false, nil, nil
	}
	return true, ws.IndexFile(uri, content), nil
}

// notIn returns uris without those in done or repeated, sorted.
func notIn(uris, done []string) []string {
	if len(uris) == 0 {
		return nil
	}
	skip := make(map[string]bool, len(done)+len(uris))
	for _, uri := range done {
		skip[uri] = true
	}
	out := make([]string, 0, len(uris))
	for _, uri := range uris {
		if !skip[uri] {
			skip[uri] = true
			out = append(out, uri)
		}
	}
	slices.Sort(out)
	return out
}
