package workspace

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/container"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	frameworkmagento "github.com/Tusk-PHP/lsp/internal/framework/magento"
	"github.com/Tusk-PHP/lsp/internal/framework/pest"
	frameworkshopware "github.com/Tusk-PHP/lsp/internal/framework/shopware"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/models"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

type Options struct {
	RootPath       string
	Framework      string
	Config         *config.Config
	Logger         *log.Logger
	BuiltinProfile symbols.BuiltinProfile
	// VendorCacheDir is where the index of the Composer dependencies is kept
	// between runs (indexing.UserCacheDir for the server); empty keeps none.
	VendorCacheDir string
}

type Bootstrapped struct {
	RootPath  string
	Framework string
	// Sources are the extensions the project's PHP is in, by its framework.
	Sources indexing.Sources
	Logger  *log.Logger
	// vendorCacheDir is Options.VendorCacheDir.
	vendorCacheDir string

	current atomic.Pointer[settings]

	Index      *symbols.Index
	Container  *container.ContainerAnalyzer
	RouteIndex *frameworklaravel.RouteIndex
	// Authorization holds a Laravel app's Gate abilities and middleware
	// names; nil for other frameworks.
	Authorization *frameworklaravel.Authorization
	// ViewData indexes the data a Laravel app passes to its views.
	ViewData *frameworklaravel.ViewData
	// LivewireEvents indexes the events a Laravel app's Livewire components
	// and views dispatch and listen for.
	LivewireEvents *livewire.Events
	// WordPressTemplates indexes the data a WordPress site, theme or plugin
	// passes to its templates.
	WordPressTemplates *frameworkwordpress.TemplateData
	// WordPressHooks indexes the calls that name the hooks of a WordPress
	// project, its Composer dependencies' included; nil in any other.
	WordPressHooks *frameworkwordpress.Hooks
	// WordPressThemes knows the files of a WordPress project's themes. It is
	// nil in other projects.
	WordPressThemes *frameworkwordpress.Themes
	// WordPressAssets indexes the scripts and styles a WordPress project
	// registers. It is nil in other projects.
	WordPressAssets *frameworkwordpress.Assets
	// Pest indexes what the project's Pest tests are bound to.
	Pest *pest.Bindings
	// ValidationExtensions are the custom validation rules a Laravel app's
	// files and packages register.
	ValidationExtensions *frameworklaravel.ValidationExtensions
	// ValidationHelpers are the project's methods that supply validation
	// rules to a rules position elsewhere.
	ValidationHelpers *frameworklaravel.ValidationHelpers
	// Aliases are the Laravel class aliases (facades by short name), read
	// with the Composer dependencies.
	Aliases       *frameworklaravel.Aliases
	SymfonyRoutes []frameworksymfony.Route
	// SymfonyCommands are the project's console commands; nil unless the
	// framework is Symfony. Filled by ScanSymfonyCommands, then kept current
	// file by file with UpdateFile.
	SymfonyCommands *frameworksymfony.CommandIndex
	// SymfonyTemplates are the project's Twig templates; nil unless the
	// framework is Symfony.
	SymfonyTemplates *frameworksymfony.Templates
	// TwigData indexes the data a Symfony project's PHP passes to its Twig
	// templates; nil unless the framework is Symfony.
	TwigData *frameworksymfony.TwigData
	// SymfonyMessageHandlers are the Messenger handlers the indexed code
	// declares; nil unless the framework is Symfony. Filled by
	// ScanSymfonyMessageHandlers, then kept current file by file: an edit
	// re-sorts only the handlers of the messages that file handles.
	SymfonyMessageHandlers *frameworksymfony.MessageHandlers
	// SymfonyForms knows the options of the form types; nil unless the
	// framework is Symfony.
	SymfonyForms *frameworksymfony.FormTypes
	// SymfonyBundles holds where the bundles the app enables live and the
	// routes and translations they bring; nil unless the framework is
	// Symfony. Filled by ScanSymfonyBundles once vendor/ is indexed.
	SymfonyBundles *frameworksymfony.BundleCatalog
	// ShopwareConfig knows the settings the config.xml files of a Shopware
	// shop or plugin declare; nil unless the framework is Shopware.
	ShopwareConfig *frameworkshopware.ConfigKeys
	// DrupalHooks knows the hooks a Drupal site documents and their
	// implementations; nil unless the framework is Drupal. Filled by
	// ScanDrupalHooks, then kept current file by file.
	DrupalHooks *frameworkdrupal.Hooks
	// DrupalPlugins knows the plugins a Drupal project's classes declare;
	// nil unless the framework is Drupal. Filled by ScanDrupalPlugins, then
	// kept current file by file.
	DrupalPlugins *frameworkdrupal.Plugins
	// DrupalRoutes knows the routes a Drupal project declares; nil unless the
	// framework is Drupal. Filled by ScanDrupalRoutes, then kept current file
	// by file.
	DrupalRoutes *frameworkdrupal.Routes
	SchemaCache  *models.SchemaCache
	Schema       *models.Schema
	// Views, Translations, ArrayKeys and EnvKeys read what a Laravel app
	// names outside its classes: views, translation keys, config files and
	// dotenv keys. Refresh forgets what they read when it changes.
	Views        *frameworklaravel.Views
	Translations *frameworklaravel.TranslationResolver
	ArrayKeys    *models.FrameworkArrayResolver
	EnvKeys      *frameworklaravel.EnvKeys

	profileMu sync.Mutex
	profile   atomic.Pointer[symbols.BuiltinProfile]

	autoloadMu      sync.Mutex
	autoloadRead    bool
	autoloadEntries []composer.AutoloadEntry
	// vendorDir is composer.VendorDir, as composer.json last named it.
	vendorDir    atomic.Pointer[string]
	projectFiles *indexing.Budget
	vendorFiles  indexing.VendorFiles
	// filesIndexed counts the files the project and Composer passes have
	// put in the index since the workspace was made; see FilesIndexed.
	filesIndexed atomic.Int64

	// modelMu guards what re-analysing one file needs from the analysis of
	// all of them: whether it began, and the columns it read, none until
	// they are known. It guards Schema too, which is set once every model has them.
	modelMu        sync.RWMutex
	modelsBegun    bool
	modelColumns   *modelColumns
	castDependents castDependents
	repositories   models.DoctrineRepositories
}

// modelColumns are the database columns models get, from the schema and,
// where it isn't read from them, from migrations.
type modelColumns struct {
	schema     *models.Schema
	migrations map[string]map[string]*models.MigrationColumn
}

func New(opts Options) *Bootstrapped {
	// File URIs are built from the root, so a relative root ("." from the
	// command line) would give URIs like file:///vendor/... that point nowhere.
	if opts.RootPath != "" {
		if abs, err := filepath.Abs(opts.RootPath); err == nil {
			opts.RootPath = abs
		}
	}
	cfg := opts.Config
	if cfg == nil {
		cfg = config.DefaultConfig()
	}

	index := symbols.NewIndexFor(opts.BuiltinProfile.Grammars)
	index.SetClassPaths(symbols.ClassPaths{Root: opts.RootPath})
	index.RegisterBuiltinsForProfile(opts.BuiltinProfile)
	index.SetOptionalNamespaces(composer.SuggestedNamespaces(opts.RootPath))
	index.SetTemplateMappings(frameworklaravel.TemplateMappings())
	if opts.Framework == "magento" {
		index.SetClassGenerator(frameworkmagento.GeneratedClasses{})
	}
	var drupalHooks *frameworkdrupal.Hooks
	var drupalPlugins *frameworkdrupal.Plugins
	var drupalRoutes *frameworkdrupal.Routes
	if opts.Framework == "drupal" {
		drupalHooks = frameworkdrupal.NewHooks()
		drupalPlugins = frameworkdrupal.NewPlugins()
		drupalRoutes = frameworkdrupal.NewRoutes(drupalPlugins)
	}
	var wpTemplates *frameworkwordpress.TemplateData
	var wpHooks *frameworkwordpress.Hooks
	var wpThemes *frameworkwordpress.Themes
	var wpAssets *frameworkwordpress.Assets
	if opts.Framework == "wordpress" {
		index.IndexFileWithSource(frameworkwordpress.WPCLIStubsURI, frameworkwordpress.WPCLIStubs, symbols.SourceBuiltin)
		wpTemplates = frameworkwordpress.NewTemplateData()
		wpHooks = frameworkwordpress.NewHooks()
		wpThemes = frameworkwordpress.NewThemes(opts.RootPath)
		wpAssets = frameworkwordpress.NewAssets()
	}

	var routeIndex *frameworklaravel.RouteIndex
	var authorization *frameworklaravel.Authorization
	var aliases *frameworklaravel.Aliases
	var viewData *frameworklaravel.ViewData
	var livewireEvents *livewire.Events
	var validationExtensions *frameworklaravel.ValidationExtensions
	var validationHelpers *frameworklaravel.ValidationHelpers
	var commands *frameworksymfony.CommandIndex
	var templates *frameworksymfony.Templates
	var twigData *frameworksymfony.TwigData
	var handlers *frameworksymfony.MessageHandlers
	var forms *frameworksymfony.FormTypes
	var bundles *frameworksymfony.BundleCatalog
	var shopwareConfig *frameworkshopware.ConfigKeys
	if opts.Framework == "shopware" {
		shopwareConfig = frameworkshopware.NewConfigKeys(opts.RootPath)
	}
	if config.FeatureFramework(opts.Framework) == "symfony" {
		commands = frameworksymfony.NewCommandIndex(index.GrammarOf)
		templates = frameworksymfony.NewTemplates(opts.RootPath, index)
		twigData = frameworksymfony.NewTwigData()
		handlers = frameworksymfony.NewMessageHandlers()
		bundles = frameworksymfony.NewBundleCatalog()
		// The index holds an open file's unsaved text.
		forms = frameworksymfony.NewFormTypes(index, func(uri string) (string, error) {
			if src := index.GetFileSource(uri); src != "" {
				return src, nil
			}
			return symbols.ReadURIText(uri)
		})
	}
	if opts.Framework == "laravel" {
		index.SetCallForwards(frameworklaravel.CallForwards())
		index.SetScopeConventions(frameworklaravel.ScopeConventions())
		index.SetCollectionFactories(frameworklaravel.CollectionFactories())
		routeIndex = frameworklaravel.NewRouteIndex(opts.RootPath, index.GrammarOf)
		authorization = frameworklaravel.NewAuthorization(opts.RootPath, index, index.GrammarOf)
		viewData = frameworklaravel.NewViewData(opts.RootPath)
		livewireEvents = livewire.NewEvents()
		validationExtensions = frameworklaravel.NewValidationExtensions(index.GrammarOf)
		validationHelpers = frameworklaravel.NewValidationHelpers(index.GrammarOf)
		aliases = frameworklaravel.NewAliases(opts.RootPath, index.GrammarOf)
		index.SetClassGenerator(aliases)
	}

	ws := &Bootstrapped{
		RootPath:               opts.RootPath,
		Framework:              opts.Framework,
		Sources:                indexing.SourcesFor(opts.Framework),
		vendorCacheDir:         opts.VendorCacheDir,
		Logger:                 opts.Logger,
		Index:                  index,
		modelColumns:           &modelColumns{},
		Container:              container.NewContainerAnalyzer(index, opts.RootPath, opts.Framework),
		RouteIndex:             routeIndex,
		Authorization:          authorization,
		ValidationExtensions:   validationExtensions,
		ViewData:               viewData,
		LivewireEvents:         livewireEvents,
		WordPressTemplates:     wpTemplates,
		WordPressHooks:         wpHooks,
		WordPressThemes:        wpThemes,
		WordPressAssets:        wpAssets,
		Pest:                   pest.NewBindings(),
		ValidationHelpers:      validationHelpers,
		Aliases:                aliases,
		SymfonyCommands:        commands,
		SymfonyTemplates:       templates,
		TwigData:               twigData,
		SymfonyMessageHandlers: handlers,
		SymfonyForms:           forms,
		SymfonyBundles:         bundles,
		ShopwareConfig:         shopwareConfig,
		DrupalHooks:            drupalHooks,
		DrupalPlugins:          drupalPlugins,
		DrupalRoutes:           drupalRoutes,
		SchemaCache:            models.NewSchemaCache(),
		Views:                  frameworklaravel.NewViews(opts.RootPath),
		Translations:           frameworklaravel.NewTranslationResolver(opts.RootPath),
		ArrayKeys:              models.NewFrameworkArrayResolver(index, opts.RootPath, opts.Framework),
		EnvKeys:                frameworklaravel.NewEnvKeys(opts.RootPath),
		projectFiles:           indexing.NewBudget(cfg.MaxIndexFiles),
	}
	ws.readVendorDir()
	ws.Container.SetPest(ws.Pest)
	if drupalPlugins != nil {
		mappings := frameworklaravel.TemplateMappings()
		maps.Copy(mappings, frameworkdrupal.StorageMappings())
		index.SetTemplateMappings(mappings)
		ws.Container.SetDrupalPlugins(drupalPlugins)
	}
	if wpTemplates != nil {
		types := &frameworkwordpress.TemplateTypes{Data: wpTemplates, Index: index}
		ws.Container.SetTemplateVar(types.VarType)
		ws.Container.SetHookTypes(&frameworkwordpress.HookTypes{Hooks: wpHooks, Index: index})
	}
	ws.current.Store(newSettings(opts.RootPath, *ws.vendorDir.Load(), cfg))
	profile := opts.BuiltinProfile
	ws.profile.Store(&profile)
	return ws
}

type settings struct {
	config    *config.Config
	vendorDir string
	exclude   indexing.Exclude
}

// newSettings is cfg for the project at root, whose packages are in
// vendorDir. An excludePaths entry of vendor, as it has by default, excludes
// that folder too when composer.json names another one.
func newSettings(root, vendorDir string, cfg *config.Config) *settings {
	exclude := indexing.NewExclude(cfg.ExcludePaths)
	if rel, err := filepath.Rel(root, vendorDir); err == nil && filepath.IsLocal(rel) && exclude.Excludes("vendor") {
		exclude = indexing.NewExclude(append(slices.Clone(cfg.ExcludePaths), "/"+filepath.ToSlash(rel)))
	}
	return &settings{config: cfg, vendorDir: vendorDir, exclude: exclude}
}

func (ws *Bootstrapped) Config() *config.Config {
	return ws.current.Load().config
}

func Build(ctx context.Context, opts Options) (*Bootstrapped, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	ws := New(opts)
	if err := ws.Load(ctx); err != nil {
		return nil, err
	}
	return ws, nil
}

func (ws *Bootstrapped) Load(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ws.IndexWorkspace()
	if err := ctx.Err(); err != nil {
		return err
	}
	ws.IndexComposerDependencies()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ws.Container.Analyze(); err != nil {
		ws.logf("container: %v", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ws.ScanSymfonyBundles()
	if err := ws.ScanRoutes(); err != nil {
		return err
	}
	ws.ScanAuthorization()
	if err := ctx.Err(); err != nil {
		return err
	}
	ws.AnalyzeModels()
	ws.ScanSymfonyCommands()
	ws.ScanSymfonyMessageHandlers()
	ws.ScanDrupalHooks()
	ws.ScanDrupalPlugins()
	ws.ScanDrupalRoutes()
	ws.ScanShopwareEntities()
	ws.Index.WarmSearchIndexes()
	ws.Index.MarkReady()
	return nil
}

type IndexedFiles struct {
	Count     int
	Truncated bool
}

func MaxIndexFilesWarning(limit int) string {
	return fmt.Sprintf("Stopped indexing at maxIndexFiles (%d files); classes in the rest of the workspace will be unknown. Set maxIndexFiles to 0 to index everything.", limit)
}

func (ws *Bootstrapped) IndexWorkspace() IndexedFiles {
	if ws == nil {
		return IndexedFiles{}
	}

	ws.logf("Indexing workspace: %s", ws.RootPath)

	current := ws.current.Load()
	ws.projectFiles.Begin()
	var ideHelperFiles []string
	var complete bool
	indexing.InOrder(indexing.Workers(), func(submit func(func() func())) {
		complete = indexing.WalkScope(ws.RootPath, ws.Sources, current.exclude, ws.projectFiles.Admit, func(path string) {
			uri := symbols.PathToURI(path)
			// Blade views declare no symbols, but the class of a Livewire
			// component written in its view; only their place is kept, for
			// references and rename, and their PHP is read when it's needed.
			if indexing.IsBlade(path) {
				submit(func() func() {
					var prepared *symbols.PreparedFile
					var volt *parser.ClassNode
					if content, err := textpos.ReadText(path); err == nil {
						ws.ViewData.IndexFile(uri, content)
						ws.LivewireEvents.IndexFile(uri, content)
						class, ok := livewire.ClassSource(content)
						if !ok {
							volt, class = livewire.FunctionalClass(uri, content)
						}
						if class != "" {
							prepared = ws.Index.PrepareFile(uri, class, symbols.SourceProject)
						}
					}
					return func() {
						if prepared != nil {
							ws.Index.CommitFile(prepared)
						}
						if volt != nil {
							ws.Index.DeclareClass(uri, volt)
						}
						ws.Index.AddTemplateFile(uri)
						ws.filesIndexed.Add(1)
					}
				})
				return
			}
			if indexing.IsIDEHelperFile(path) {
				ideHelperFiles = append(ideHelperFiles, path)
				return
			}
			submit(func() func() {
				content, err := textpos.ReadText(path)
				if err != nil {
					return nil
				}
				prepared := ws.Index.PrepareFile(uri, content, symbols.SourceProject)
				ws.ViewData.IndexFile(uri, content)
				ws.LivewireEvents.IndexFile(uri, content)
				ws.WordPressTemplates.IndexFile(uri, content)
				ws.WordPressThemes.AddFile(uri)
				ws.WordPressHooks.IndexFile(uri, content, prepared.File())
				ws.WordPressAssets.IndexFile(uri, content, prepared.File())
				ws.Pest.IndexFile(uri, content, prepared.File())
				ws.TwigData.IndexFile(uri, content)
				ws.ValidationExtensions.IndexFile(uri, content)
				ws.ValidationHelpers.IndexFile(uri, content)
				return func() {
					ws.Index.CommitFile(prepared)
					ws.filesIndexed.Add(1)
				}
			})
		})
	})
	ws.ValidationExtensions.SetTruncated(!complete)
	if !complete {
		ws.logf("%s", MaxIndexFilesWarning(current.config.MaxIndexFiles))
	}

	for _, path := range ideHelperFiles {
		if content, err := textpos.ReadText(path); err == nil {
			ws.Index.IndexIDEHelperFile(symbols.PathToURI(path), content)
			ws.logf("Indexed IDE helper: %s", filepath.Base(path))
		}
	}

	count := ws.projectFiles.Finish()
	ws.logf("Indexed %d PHP files", count)
	return IndexedFiles{Count: count, Truncated: !complete}
}

// FilesIndexed is how many files IndexWorkspace and the Composer pass have
// put in the index since the workspace was made, both counted as each file
// is committed. It only grows, so a caller reporting progress reads it at the
// start and subtracts. The total isn't known ahead: the walk runs only a few
// files ahead of the parsing.
func (ws *Bootstrapped) FilesIndexed() int64 {
	if ws == nil {
		return 0
	}
	return ws.filesIndexed.Load()
}

func (ws *Bootstrapped) WalkSources(dir string, visit func(path string, info fs.FileInfo) error) {
	indexing.WalkSources(ws.RootPath, dir, ws.Sources, ws.current.Load().exclude, visit)
}

func (ws *Bootstrapped) excludedDir(path string) bool {
	return ws.current.Load().exclude.ExcludesDir(ws.RootPath, path)
}

// IndexComposerDependencies indexes the project's Composer dependencies,
// reading back from the vendor cache, when there is one, the files that
// haven't changed since it was written, and writing it again afterwards if
// they differ from what it holds.
func (ws *Bootstrapped) IndexComposerDependencies() int {
	if ws == nil {
		return 0
	}
	return ws.indexComposerDependenciesCached(func(string) bool { return false })
}

// indexComposerDependenciesCached is indexComposerDependencies with the
// vendor cache: after a Composer change only the files of the packages it
// installed or updated are parsed.
func (ws *Bootstrapped) indexComposerDependenciesCached(editorOwns func(path string) bool) int {
	cache := indexing.OpenVendorCache(ws.vendorCacheDir, ws.RootPath, ws.Framework, ws.Index.Grammars().String())
	count := ws.indexComposerDependencies(editorOwns, cache)
	if err := cache.Close(); err != nil {
		ws.logf("vendor cache: %v", err)
	}
	return count
}

// mayRegisterValidation flags a file in the vendor cache whose source may
// register Laravel validation rules: it is read again when it is read back.
const mayRegisterValidation = 1

// namesHooks flags one whose source names WordPress hooks, which is read
// again too.
const namesHooks = 2

// registersAssets flags one whose source registers WordPress scripts or
// styles, which is read again too.
const registersAssets = 4

func (ws *Bootstrapped) indexComposerDependencies(editorOwns func(path string) bool, cache *indexing.VendorCache) int {
	ws.Index.SetClassPaths(composer.ClassPaths(ws.RootPath, ws.autoload()))
	if ws.Aliases != nil {
		ws.Aliases.Load()
	}

	vendorFiles := map[string]struct{}{}
	cached := 0
	commits := newVendorCommits(ws.Index.CommitFiles, time.Now)
	indexing.InOrder(indexing.Workers(), func(submit func(func() func())) {
		indexVendorFile := func(path string) {
			uri := symbols.PathToURI(path)
			if editorOwns(path) {
				submit(func() func() {
					return func() { vendorFiles[uri] = struct{}{} }
				})
				return
			}
			submit(func() func() {
				var stamp indexing.Stamp
				cacheable := false
				if cache != nil {
					stamp, cacheable = indexing.StampOf(path)
				}
				if cacheable {
					if read := ws.readCachedVendorFile(cache, path, uri, stamp, commits.add); read != nil {
						return func() {
							read()
							cached++
							vendorFiles[uri] = struct{}{}
							ws.filesIndexed.Add(1)
						}
					}
				}
				content, err := textpos.ReadText(path)
				if err != nil {
					return nil
				}
				prepared := ws.Index.PrepareFile(uri, content, symbols.SourceVendor)
				var flags byte
				if ws.ValidationExtensions.IndexFile(uri, content) {
					flags |= mayRegisterValidation
				}
				if ws.WordPressHooks.IndexFile(uri, content, nil) {
					flags |= namesHooks
				}
				if ws.WordPressAssets.IndexFile(uri, content, nil) {
					flags |= registersAssets
				}
				var payload []byte
				if cacheable && int64(len(content)) == stamp.Size {
					payload, cacheable = symbols.EncodePrepared(prepared)
				}
				return func() {
					commits.add(prepared)
					vendorFiles[uri] = struct{}{}
					ws.filesIndexed.Add(1)
					if cacheable {
						cache.Add(path, stamp, flags, payload)
					}
				}
			})
		}
		for _, entry := range ws.autoload() {
			switch {
			case entry.IsFile && entry.IsVendor:
				indexVendorFile(entry.Path)
			case entry.IsFile && editorOwns(entry.Path):
			case entry.IsFile:
				path := entry.Path
				submit(func() func() {
					content, err := textpos.ReadText(path)
					if err != nil {
						return nil
					}
					uri := symbols.PathToURI(path)
					prepared := ws.Index.PrepareFile(uri, content, symbols.SourceProject)
					ws.ValidationExtensions.IndexFile(uri, content)
					ws.ValidationHelpers.IndexFile(uri, content)
					ws.WordPressHooks.IndexFile(uri, content, prepared.File())
					ws.WordPressAssets.IndexFile(uri, content, prepared.File())
					ws.Pest.IndexFile(uri, content, prepared.File())
					return func() {
						commits.add(prepared)
						ws.filesIndexed.Add(1)
					}
				})
			case entry.IsVendor:
				indexing.WalkFiles(entry.Path, indexing.Workers(), func(path string, _ fs.DirEntry) {
					if strings.HasSuffix(path, ".php") || ws.Sources.Has(path) && !indexing.IsTemplate(path) {
						indexVendorFile(path)
					}
				})
			}
		}
		if ws.Framework == "drupal" {
			for _, path := range frameworkdrupal.DrushIncludes(*ws.vendorDir.Load()) {
				indexVendorFile(path)
			}
		}
	})
	commits.flush()
	removed := ws.Index.RemoveVendorFilesExcept(vendorFiles)
	for uri := range ws.vendorFiles.Replace(vendorFiles) {
		if _, kept := vendorFiles[uri]; !kept {
			ws.ValidationExtensions.IndexFile(uri, "")
			ws.WordPressHooks.IndexFile(uri, "", nil)
			ws.WordPressAssets.IndexFile(uri, "", nil)
		}
	}

	ws.logf("Indexed %d vendor PHP files from Composer dependencies (%d read back from the cache), removed %d that are no longer installed", len(vendorFiles), cached, removed)
	return len(vendorFiles)
}

// readCachedVendorFile reads the file at path back from cache when it holds
// it with stamp, and returns what commits it, or nil.
func (ws *Bootstrapped) readCachedVendorFile(cache *indexing.VendorCache, path, uri string, stamp indexing.Stamp, commit func(*symbols.PreparedFile)) func() {
	cached := cache.Lookup(path, stamp)
	if cached == nil {
		return nil
	}
	prepared, err := symbols.DecodePrepared(uri, cached.Payload)
	if err != nil {
		return nil
	}
	if cached.Flags&mayRegisterValidation != 0 && ws.ValidationExtensions != nil || cached.Flags&(namesHooks|registersAssets) != 0 {
		content, err := textpos.ReadText(path)
		if err != nil {
			return nil
		}
		ws.ValidationExtensions.IndexFile(uri, content)
		ws.WordPressHooks.IndexFile(uri, content, nil)
		ws.WordPressAssets.IndexFile(uri, content, nil)
	}
	return func() {
		commit(prepared)
		cache.Hit(path)
	}
}

// IsVendorFile reports whether uri is one of the files the last
// IndexComposerDependencies indexed from the project's Composer
// dependencies.
func (ws *Bootstrapped) IsVendorFile(uri string) bool {
	return ws.vendorFiles.Has(uri)
}

// ScanAuthorization reads a Laravel app's Gate abilities and middleware
// names.
func (ws *Bootstrapped) ScanAuthorization() {
	if ws == nil || ws.Authorization == nil {
		return
	}
	var files []string
	ws.WalkSources(ws.RootPath, func(path string, _ fs.FileInfo) error {
		if ws.Sources.Has(path) && !indexing.IsBlade(path) {
			files = append(files, path)
		}
		return nil
	})
	ws.Authorization.ScanWorkspace(ws.autoload(), files)
}

func (ws *Bootstrapped) ScanRoutes() error {
	if ws == nil {
		return nil
	}
	if ws.RouteIndex != nil {
		if err := ws.RouteIndex.ScanWorkspace(); err != nil {
			return err
		}
	}
	if config.FeatureFramework(ws.Framework) == "symfony" {
		ws.SymfonyRoutes = frameworksymfony.DiscoverRoutes(ws.Index, ws.SymfonyBundles)
	}
	return nil
}

// AnalyzeModels gives the models of the whole project the members their
// relations, accessors, casts and database columns make. It can take as long
// as the database takes to answer, and an edit never waits for it, so either
// can add a file's members last. None is lost: the analysis is marked as begun
// before it reads a file, and its columns are kept before it adds them to a
// model, so an edit it doesn't see finds both, in AnalyzeModelFile.
func (ws *Bootstrapped) AnalyzeModels() {
	ws.AnalyzeModelClasses()
	ws.AnalyzeModelSchema()
}

func (ws *Bootstrapped) AnalyzeModelClasses() {
	if ws == nil {
		return
	}
	ws.modelMu.Lock()
	ws.modelsBegun = true
	ws.modelMu.Unlock()
	switch config.FeatureFramework(ws.Framework) {
	case "laravel":
		models.AnalyzeEloquentModels(ws.Index, ws.RootPath, ws.castDependents.set)
		// Livewire computed properties are members made from methods too.
		livewire.AddAllMembers(ws.Index)
		ws.LivewireEvents.AddVendorListeners(ws.Index)
	case "symfony":
		models.AnalyzeDoctrineEntities(ws.Index, ws.RootPath, &ws.repositories)
	}
}

func (ws *Bootstrapped) AnalyzeModelSchema() {
	if ws == nil {
		return
	}
	schema, _ := models.ScanSchema(ws.RootPath, ws.Framework, ws.Config(), ws.Logger, ws.SchemaCache)
	columns := &modelColumns{schema: schema}
	if ws.Framework == "laravel" && (schema == nil || schema.Source != models.SchemaSourceMigrations) {
		columns.migrations = models.ScanMigrationColumns(ws.RootPath)
	}
	ws.setModelColumns(columns)
	models.InjectDatabaseSchema(ws.Index, ws.RootPath, ws.Framework, schema)
	models.InjectMigrationColumns(ws.Index, columns.migrations)
	ws.modelMu.Lock()
	ws.Schema = schema
	ws.modelMu.Unlock()
}

func (ws *Bootstrapped) setModelColumns(columns *modelColumns) {
	ws.modelMu.Lock()
	defer ws.modelMu.Unlock()
	ws.modelColumns = columns
}

// ScanSymfonyBundles reads what the bundles the app enables bring: their
// routing files and translation catalogues. It reads vendor/, so it runs once
// the workspace and its dependencies are indexed, off any request path.
func (ws *Bootstrapped) ScanSymfonyBundles() {
	if ws == nil || ws.SymfonyBundles == nil {
		return
	}
	ws.SymfonyBundles.Scan(ws.RootPath, ws.Index)
}

// ScanSymfonyCommands finds the console commands the project declares. It
// reads every indexed project file, so it runs once the workspace is indexed,
// off any request path.
func (ws *Bootstrapped) ScanSymfonyCommands() {
	if ws == nil || ws.SymfonyCommands == nil {
		return
	}
	ws.SymfonyCommands.Scan(ws.Index)
}

// ScanSymfonyMessageHandlers finds the Messenger handlers in everything
// indexed, the app's and its dependencies'. It reads the index only, so it
// runs once indexing is done.
func (ws *Bootstrapped) ScanSymfonyMessageHandlers() {
	if ws == nil || ws.SymfonyMessageHandlers == nil {
		return
	}
	ws.SymfonyMessageHandlers.Scan(ws.Index)
}

// ScanDrupalHooks finds the hooks a Drupal site documents in its *.api.php
// files and the functions and methods that implement them. It reads the
// index only, so it runs once indexing is done.
func (ws *Bootstrapped) ScanDrupalHooks() {
	if ws == nil || ws.DrupalHooks == nil {
		return
	}
	ws.DrupalHooks.Scan(ws.Index)
}

// ScanDrupalPlugins finds the plugins a Drupal project's classes declare. It
// reads the index only, so it runs once indexing is done.
func (ws *Bootstrapped) ScanDrupalPlugins() {
	if ws == nil || ws.DrupalPlugins == nil {
		return
	}
	ws.DrupalPlugins.Scan(ws.Index)
}

// ScanDrupalRoutes finds the routes a Drupal project declares, in its routing
// files and its indexed classes, so it runs once indexing is done.
func (ws *Bootstrapped) ScanDrupalRoutes() {
	if ws == nil {
		return
	}
	ws.DrupalRoutes.Scan(ws.RootPath, ws.Index)
}

// ScanShopwareEntities finds the DAL entities a Shopware project's indexed
// code defines, whose repositories are container services. It reads the
// index only, so it runs once indexing is done.
func (ws *Bootstrapped) ScanShopwareEntities() {
	if ws == nil {
		return
	}
	ws.Container.ScanShopwareEntities()
}

// UpdateFile keeps what the workspace derives file by file current after
// uri was re-indexed with source: the models it declares, its console
// commands and its Messenger handlers. Its work grows with the file only.
func (ws *Bootstrapped) UpdateFile(uri, source string) {
	if ws == nil {
		return
	}
	ws.AnalyzeModelFile(uri, source)
	if config.FeatureFramework(ws.Framework) == "laravel" {
		livewire.AddMembers(ws.Index, uri)
	}
	if !ws.Index.InVendorDir(uri) {
		ws.SymfonyCommands.UpdateFile(uri, source)
	}
	ws.SymfonyMessageHandlers.UpdateFile(ws.Index, uri)
	ws.SymfonyForms.UpdateFile(uri)
	ws.DrupalHooks.UpdateFile(ws.Index, uri)
	ws.DrupalPlugins.UpdateFile(ws.Index, uri)
	ws.DrupalRoutes.UpdateFile(ws.Index, uri)
	ws.Container.UpdateShopwareEntities(uri)
}

// AnalyzeModelFile re-runs model analysis for the models declared in one file
// after it was re-indexed, which drops the members model analysis added to
// them (relations, accessors, database columns). source is the file's
// current text. It does nothing until AnalyzeModels has begun, which then
// reads the file itself, and its work grows with the file only.
func (ws *Bootstrapped) AnalyzeModelFile(uri, source string) {
	if ws == nil {
		return
	}
	begun, columns := ws.modelAnalysis()
	if !begun {
		return
	}
	for {
		ws.castDependents.set(uri, models.AnalyzeModelFile(ws.Index, ws.RootPath, ws.Framework, uri, source, columns.schema, columns.migrations, &ws.repositories))
		// Columns found meanwhile may have been added to the file's models
		// before their casts, which make a nullable column's type nullable.
		_, latest := ws.modelAnalysis()
		if latest == columns {
			return
		}
		columns = latest
	}
}

func (ws *Bootstrapped) modelAnalysis() (begun bool, columns *modelColumns) {
	ws.modelMu.RLock()
	defer ws.modelMu.RUnlock()
	return ws.modelsBegun, ws.modelColumns
}

// SchemaIsLive reports whether the database columns given to models were
// read from a live database, which lists every column of a table, rather
// than worked out from migrations, which can miss some.
func (ws *Bootstrapped) SchemaIsLive() bool {
	if ws == nil {
		return false
	}
	ws.modelMu.RLock()
	defer ws.modelMu.RUnlock()
	return ws.Schema != nil && ws.Schema.Source == models.SchemaSourceLive
}

func (ws *Bootstrapped) logf(format string, args ...any) {
	if ws != nil && ws.Logger != nil {
		ws.Logger.Printf(format, args...)
	}
}
