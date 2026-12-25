// Package session builds and connects the analysis for a project once, for
// every transport: the language server, the MCP server and the CLI get their
// diagnostics and editor features through a Session, and none of them
// builds rules or wires resolvers between those providers itself. A transport
// adds only what is its own, such as client capabilities.
package session

import (
	"context"
	"io"
	"log"

	"github.com/Tusk-PHP/lsp/internal/analyzer"
	"github.com/Tusk-PHP/lsp/internal/checks"
	"github.com/Tusk-PHP/lsp/internal/completion"
	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/diagnostics"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/hover"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/inlayhint"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

// Options say how a session reads files and where it logs.
type Options struct {
	// Read returns a file's source by URI: the editor's unsaved buffer when
	// it has one, else the file on disk. Blade views read the components
	// they use through it. Nil reads from disk.
	Read func(uri string) string
	// Logger receives the workspace build's messages, the external tools'
	// output (PHPStan, Pint) and the failures of native rules. Nil discards
	// them.
	Logger *log.Logger
	// VendorCacheDir is workspace.Options.VendorCacheDir, for Open.
	VendorCacheDir string
}

func (o Options) logger() *log.Logger {
	if o.Logger == nil {
		return log.New(io.Discard, "", 0)
	}
	return o.Logger
}

// Session is the analysis wired over one workspace.
type Session struct {
	ws         *workspace.Bootstrapped
	diag       *diagnostics.Provider
	providers  *frameworklaravel.Providers
	components *frameworklaravel.Components
	blade      *blade.Features
	viewTypes  *frameworklaravel.ViewTypes

	symfonyTranslations *frameworksymfony.TranslationResolver
	completion          *completion.Provider
	hover               *hover.Provider
	inlayHint           *inlayhint.Provider
	analyzer            *analyzer.Analyzer
}

// New wires the analysis over ws, which may still be indexing: findings
// that depend on the whole index wait until it is ready.
func New(ws *workspace.Bootstrapped, opts Options) *Session {
	read := opts.Read
	if read == nil {
		read = readFile
	}
	logger := opts.logger()

	s := &Session{ws: ws}
	cfg := ws.Config()
	engine := container.NewEngine(ws.Index, ws.Container)

	s.diag = diagnostics.NewProvider(ws.Index, ws.Framework, ws.RootPath, logger, cfg)
	s.diag.ResolveTypes(ws.Container)
	s.diag.BuilderMemberChecker = diagnostics.NewIndexMemberChecker(ws.Index, ws.SchemaIsLive)
	s.diag.Profile = ws.Profile

	s.providers = frameworklaravel.NewProviders(ws.RootPath, ws.Index)
	ws.Views.SetProviders(s.providers)
	s.components = frameworklaravel.NewComponents(ws.RootPath, ws.Index, s.providers, read)
	s.blade = &blade.Features{Views: ws.Views, Components: s.components, Read: read, Custom: s.providers.Custom}
	s.diag.Blade = s.blade
	var livewireViews *livewire.Views
	if ws.ViewData != nil {
		s.viewTypes = &frameworklaravel.ViewTypes{
			Data:     ws.ViewData,
			Index:    ws.Index,
			Read:     read,
			Resolver: engine.Resolver,
		}
		s.diag.ViewTypes = s.viewTypes
		livewireViews = &livewire.Views{
			Index:    ws.Index,
			Resolver: engine.Resolver,
			Read:     read,
			Component: func(uri string) (string, bool) {
				in := s.viewTypes.For(uri)
				return in.This, in.ThisOnly
			},
			Renderers:  s.viewTypes.Components,
			Given:      s.viewTypes.Given,
			Custom:     s.providers.Custom,
			Components: s.components,
			Sources:    s.providers.Livewire,
			View: func(class *symbols.Symbol) string {
				uri, _ := ws.Views.ViewURI(ws.ViewData.ViewOf(class.URI, class.FQN))
				return uri
			},
			Events: ws.LivewireEvents,
		}
		s.diag.Livewire = livewireViews
	}

	s.symfonyTranslations = frameworksymfony.NewTranslationResolver(ws.RootPath)
	s.symfonyTranslations.SetBundles(ws.SymfonyBundles)

	var twigTypes *frameworksymfony.TwigTypes
	if ws.TwigData != nil {
		twigTypes = &frameworksymfony.TwigTypes{
			Data:      ws.TwigData,
			Templates: ws.SymfonyTemplates,
			Index:     ws.Index,
			ServiceClass: func(id string) string {
				if binding := ws.Container.ResolveDependency(id); binding != nil {
					return binding.Concrete
				}
				return ""
			},
		}
	}

	s.completion = completion.NewProvider(ws.Index, ws.Container, ws.Framework)
	s.completion.SetArrayResolver(ws.ArrayKeys)
	s.completion.SetEnvKeys(ws.EnvKeys)
	if ws.RouteIndex != nil {
		s.completion.SetLaravelRouteIndex(ws.RouteIndex)
	}
	s.completion.SetLaravelAuthorization(ws.Authorization)
	s.completion.SetViewResolver(ws.Views)
	s.completion.SetTranslationResolver(ws.Translations)
	s.completion.SetSymfonyTranslationResolver(s.symfonyTranslations)
	s.completion.SetSymfonyCommands(ws.SymfonyCommands)
	s.completion.SetSymfonyTemplates(ws.SymfonyTemplates)
	s.completion.SetTwigTypes(twigTypes)
	s.completion.SetSymfonyForms(ws.SymfonyForms)
	s.completion.SetSymfonyBundles(ws.SymfonyBundles)
	s.completion.SetShopwareConfig(ws.ShopwareConfig)
	s.completion.SetDrupalHooks(ws.DrupalHooks)
	s.completion.SetWordPressHooks(ws.WordPressHooks)
	s.completion.SetWordPressThemes(ws.WordPressThemes)
	s.completion.SetWordPressAssets(ws.WordPressAssets)
	s.completion.SetDrupalPlugins(ws.DrupalPlugins)
	s.completion.SetDrupalRoutes(ws.DrupalRoutes)
	s.completion.SetLivewireViews(livewireViews)
	if ws.Authorization != nil {
		s.diag.Authorization, s.diag.AuthNames = ws.Authorization, s.completion
	}
	if ws.SymfonyMessageHandlers != nil {
		s.diag.MessageHandlers, s.diag.MessengerConfig = ws.SymfonyMessageHandlers, ws.Container
	}

	s.hover = hover.NewProvider(ws.Index, ws.Container, ws.Framework)
	s.hover.SetLaravelAuthorization(ws.Authorization)
	s.hover.SetArrayResolver(ws.ArrayKeys)
	s.hover.SetEnvKeys(ws.EnvKeys)
	s.hover.SetShopwareConfig(ws.ShopwareConfig)
	s.hover.SetDrupalHooks(ws.DrupalHooks)
	s.hover.SetWordPressHooks(ws.WordPressHooks)
	s.hover.SetDrupalPlugins(ws.DrupalPlugins)
	s.hover.SetTwigTypes(twigTypes)
	s.hover.SetLivewireViews(livewireViews)

	validationRules := frameworklaravel.NewValidationRules(ws.Index, ws.ValidationExtensions, ws.ValidationHelpers, read)
	s.completion.SetValidationRules(validationRules)
	s.hover.SetValidationRules(validationRules)
	s.diag.ValidationRules = validationRules

	s.inlayHint = inlayhint.NewProvider(ws.Index, ws.Container)

	s.analyzer = analyzer.NewAnalyzer(ws.Index, ws.Container)
	if ws.RouteIndex != nil {
		s.analyzer.SetLaravelRouteIndex(ws.RouteIndex)
	}
	s.analyzer.SetLaravelAuthorization(ws.Authorization)
	s.analyzer.SetViewResolver(ws.Views)
	s.analyzer.SetTranslationResolver(ws.Translations)
	s.analyzer.SetArrayResolver(ws.ArrayKeys)
	s.analyzer.SetEnvKeys(ws.EnvKeys)
	s.analyzer.SetSymfonyTranslationResolver(s.symfonyTranslations)
	s.analyzer.SetSymfonyCommands(ws.SymfonyCommands)
	s.analyzer.SetSymfonyTemplates(ws.SymfonyTemplates)
	s.analyzer.SetTwigTypes(twigTypes)
	s.analyzer.SetSymfonyForms(ws.SymfonyForms)
	s.analyzer.SetSymfonyMessageHandlers(ws.SymfonyMessageHandlers)
	s.analyzer.SetSymfonyBundles(ws.SymfonyBundles)
	s.analyzer.SetShopwareConfig(ws.ShopwareConfig)
	s.analyzer.SetDrupalHooks(ws.DrupalHooks)
	s.analyzer.SetWordPressHooks(ws.WordPressHooks)
	s.analyzer.SetWordPressThemes(ws.WordPressThemes)
	s.analyzer.SetWordPressAssets(ws.WordPressAssets)
	s.analyzer.SetDrupalPlugins(ws.DrupalPlugins)
	s.analyzer.SetDrupalRoutes(ws.DrupalRoutes)
	s.analyzer.SetLivewireViews(livewireViews)
	s.analyzer.SetViewPHP(func(uri, text string) *blade.Document {
		return blade.CompileWith(text, blade.CompileOptions{Vars: s.viewTypes.For(uri).BladeVars(), Custom: s.providers.Custom()})
	})
	s.SetConfig(cfg)
	return s
}

// Open loads the project at root (its .tusk-php.json, framework and PHP
// profile), indexes it completely, and wires the analysis over it. Use it
// for one-shot runs; a long-lived server indexes in the background and
// calls New.
func Open(ctx context.Context, root string, opts Options) (*Session, error) {
	project, err := workspace.LoadProject(root, nil)
	if err != nil {
		return nil, err
	}
	ws, err := workspace.Build(ctx, workspace.Options{
		RootPath:       root,
		Framework:      project.Framework,
		Config:         project.Config,
		Logger:         opts.logger(),
		BuiltinProfile: project.Profile,
		VendorCacheDir: opts.VendorCacheDir,
	})
	if err != nil {
		return nil, err
	}
	return New(ws, opts), nil
}

// Config is the project's current configuration.
func (s *Session) Config() *config.Config { return s.ws.Config() }

// SetConfig hands a configuration to every provider that reads settings:
// diagnostics, completion's auto-import alias style and hover. New calls it
// once; a transport calls it again whenever the settings change. The
// workspace takes a new configuration separately, in Refresh.
func (s *Session) SetConfig(cfg *config.Config) {
	s.diag.SetConfig(cfg)
	s.completion.SetAutoImportAliasStyle(cfg.AutoImport.AliasStyle)
	s.hover.SetConfig(cfg)
}

// ReanalyzeSaved works out the on-save rules' findings again, under the
// current settings, for every saved file it holds findings for; a newer
// save meanwhile keeps its own.
func (s *Session) ReanalyzeSaved() {
	s.diag.ReanalyzeSaved()
}

// RecheckSaved works out the on-save rules' findings again for every saved
// file it holds findings for, against the index as it is now, after another
// file's declarations changed; a newer save meanwhile keeps its own.
func (s *Session) RecheckSaved() {
	s.diag.RecheckSaved()
}

// Analyze returns a file's diagnostics while it is being edited: the fast
// rules, plus the latest on-save and external-tool results for it.
func (s *Session) Analyze(uri, source string) []diagnostics.Diagnostic {
	return s.diag.Analyze(uri, source)
}

// AnalyzeAll returns every diagnostic for a file as it is on disk, on-save
// rules included, computed now: for one-shot runs such as `tusk-php check`
// and the MCP diagnostics tool.
func (s *Session) AnalyzeAll(uri, source string) []diagnostics.Diagnostic {
	return s.diag.AnalyzeAll(uri, source)
}

// Saved runs the on-save rules over a saved file and keeps their findings
// for Analyze to report.
func (s *Session) Saved(uri, source string) {
	s.diag.AnalyzeOnSave(uri, source)
}

// RunTools runs the configured external tools (PHPStan, Pint) over a saved
// file and keeps their findings for Analyze to report. A newer run for the
// file, Closed, StopTools or new tool settings stop it, and its findings are
// dropped. It reports false only when a newer run for the file took over.
func (s *Session) RunTools(uri, filePath string) bool {
	return s.diag.RunTools(uri, filePath)
}

// StopTools stops every external tool run in progress.
func (s *Session) StopTools() {
	s.diag.StopTools()
}

// Closed forgets what was kept for a file.
func (s *Session) Closed(uri string) {
	s.diag.ClearCache(uri)
}

// NativeFindings returns what every native rule finds in a PHP file's
// source, with nothing filtered or suppressed: the raw findings introspection
// shows.
func (s *Session) NativeFindings(uri, source string) []checks.Finding {
	return s.diag.NativeFindings(uri, source)
}

// SourceFiles lists the project's own files that are checked: its indexed
// PHP files and Blade views, as paths, vendor/ included.
func (s *Session) SourceFiles() []string {
	var paths []string
	for _, uri := range s.ws.Index.GetAllFileURIs() {
		// A Blade view that declares a Livewire component's class is
		// indexed too: it is listed with the views below.
		if path, err := symbols.URIToPath(uri); err == nil && s.ws.Sources.Has(path) && !indexing.IsBlade(path) {
			paths = append(paths, path)
		}
	}
	// Blade views declare no symbols, but they are checked like the rest.
	for _, uri := range s.ws.Index.TemplateFileURIs() {
		if path, err := symbols.URIToPath(uri); err == nil && indexing.IsBlade(path) {
			paths = append(paths, path)
		}
	}
	return paths
}

// Completion answers completion requests. A transport sets only its
// client's own preferences on it, such as lazy resolution.
func (s *Session) Completion() *completion.Provider { return s.completion }

// Hover answers hover requests. A transport adds only what it owns, such as
// a coverage store it keeps current.
func (s *Session) Hover() *hover.Provider { return s.hover }

// InlayHints answers inlay hint requests.
func (s *Session) InlayHints() *inlayhint.Provider { return s.inlayHint }

// Analyzer answers definition, references, symbols, rename and signature
// help. A transport adds only what it owns, such as the commands its client
// can run.
func (s *Session) Analyzer() *analyzer.Analyzer { return s.analyzer }

// Views resolves Laravel view names, with the project's registered
// namespaces.
func (s *Session) Views() *frameworklaravel.Views { return s.ws.Views }

// BladeProviders are what the project's service providers register with
// Blade.
func (s *Session) BladeProviders() *frameworklaravel.Providers { return s.providers }

// Components are the project's Blade components; invalidate them when a
// component class or view changes.
func (s *Session) Components() *frameworklaravel.Components { return s.components }

// Blade serves completion, hover and definition inside Blade views.
func (s *Session) Blade() *blade.Features { return s.blade }

// ViewTypes types the variables Blade views receive; nil outside a Laravel
// app.
func (s *Session) ViewTypes() *frameworklaravel.ViewTypes { return s.viewTypes }

// FindTools looks for the external tools (PHPStan, Pint) again, after
// Composer changed the project's packages.
func (s *Session) FindTools() {
	s.diag.FindTools()
}

// CanFormat reports whether Format can run: the project has Pint and
// pintEnabled is on.
func (s *Session) CanFormat() bool {
	return s.diag.CanFormat()
}

// Format returns the edits Pint makes to a document's text, under the
// project's Pint configuration, with columns in bytes. Pint runs on a
// temporary copy, so the file on disk is never touched. Without Pint, or when
// it fails, there are no edits; failures go to the log. The result is never
// nil, so no edits is an empty list.
func (s *Session) Format(ctx context.Context, source string) []protocol.TextEdit {
	formatted, ok := s.diag.Format(ctx, source)
	if !ok {
		return []protocol.TextEdit{}
	}
	edits := diagnostics.FormatEdits(source, formatted)
	out := make([]protocol.TextEdit, len(edits))
	for i, e := range edits {
		out[i] = protocol.TextEdit{Range: e.Range, NewText: e.NewText}
	}
	return out
}
