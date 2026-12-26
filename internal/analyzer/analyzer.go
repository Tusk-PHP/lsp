package analyzer

import (
	"github.com/Tusk-PHP/lsp/internal/container"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	frameworkshopware "github.com/Tusk-PHP/lsp/internal/framework/shopware"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/models"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

type Analyzer struct {
	index               *symbols.Index
	container           *container.ContainerAnalyzer
	engine              *resolve.Engine
	framework           string
	routes              *frameworklaravel.RouteIndex
	authorization       *frameworklaravel.Authorization
	views               *frameworklaravel.Views
	translations        *frameworklaravel.TranslationResolver
	envKeys             *frameworklaravel.EnvKeys
	arrayResolver       *models.FrameworkArrayResolver
	symfonyTranslations *frameworksymfony.TranslationResolver
	symfonyCommands     *frameworksymfony.CommandIndex
	symfonyTemplates    *frameworksymfony.Templates
	twigTypes           *frameworksymfony.TwigTypes
	livewireViews       *livewire.Views
	viewPHP             func(uri, text string) *blade.Document
	// scanning is held while the project's files are scanned (see scanFiles).
	scanning        chan struct{}
	symfonyHandlers *frameworksymfony.MessageHandlers
	symfonyForms    *frameworksymfony.FormTypes
	symfonyBundles  *frameworksymfony.BundleCatalog
	shopwareConfig  *frameworkshopware.ConfigKeys
	drupalHooks     *frameworkdrupal.Hooks
	wordpressHooks  *frameworkwordpress.Hooks
	wordpressThemes *frameworkwordpress.Themes
	wordpressAssets *frameworkwordpress.Assets
	drupalPlugins   *frameworkdrupal.Plugins
	drupalRoutes    *frameworkdrupal.Routes
	// clientCommands lists the commands the client handles itself, from the
	// clientCommands initialization option. Code actions whose result only
	// makes sense client-side (e.g. copying to the clipboard) are offered only
	// when their command is listed here.
	clientCommands map[protocol.CommandName]bool
}

func NewAnalyzer(index *symbols.Index, ca *container.ContainerAnalyzer) *Analyzer {
	framework := ""
	if ca != nil {
		framework = ca.Framework()
	}
	return &Analyzer{index: index, container: ca, engine: container.NewEngine(index, ca), framework: framework, scanning: make(chan struct{}, 1)}
}

func (a *Analyzer) SetTranslationResolver(resolver *frameworklaravel.TranslationResolver) {
	a.translations = resolver
}

func (a *Analyzer) SetEnvKeys(keys *frameworklaravel.EnvKeys) {
	a.envKeys = keys
}

// SetArrayResolver gives go-to-definition the app's configuration files, so
// a config() key leads to where it is declared.
func (a *Analyzer) SetArrayResolver(resolver *models.FrameworkArrayResolver) {
	a.arrayResolver = resolver
}

func (a *Analyzer) SetSymfonyTranslationResolver(resolver *frameworksymfony.TranslationResolver) {
	a.symfonyTranslations = resolver
}

// SetSymfonyForms gives go-to-definition the options of the form types, so
// an option's key leads to where the type defines it.
func (a *Analyzer) SetSymfonyForms(forms *frameworksymfony.FormTypes) {
	a.symfonyForms = forms
}

// SetSymfonyMessageHandlers gives go-to-implementation the Messenger
// handlers, so a message class leads to the handlers it is sent to.
func (a *Analyzer) SetSymfonyMessageHandlers(handlers *frameworksymfony.MessageHandlers) {
	a.symfonyHandlers = handlers
}

// SetSymfonyTemplates gives go-to-definition the project's Twig templates.
func (a *Analyzer) SetSymfonyTemplates(templates *frameworksymfony.Templates) {
	a.symfonyTemplates = templates
}

// SetSymfonyCommands gives go-to-definition the project's console commands,
// for the name argument of a console application's find(), get() and has().
func (a *Analyzer) SetSymfonyCommands(commands *frameworksymfony.CommandIndex) {
	a.symfonyCommands = commands
}

// SetSymfonyBundles gives go-to-definition the routes the app imports from
// its bundles, for route names.
func (a *Analyzer) SetSymfonyBundles(bundles *frameworksymfony.BundleCatalog) {
	a.symfonyBundles = bundles
}

// SetShopwareConfig gives go-to-definition the settings a Shopware
// project's config.xml files declare, so a SystemConfigService key leads to
// its field.
func (a *Analyzer) SetShopwareConfig(keys *frameworkshopware.ConfigKeys) {
	a.shopwareConfig = keys
}

// SetClientCommands records the commands the client says it handles itself.
func (a *Analyzer) SetClientCommands(commands []protocol.CommandName) {
	a.clientCommands = make(map[protocol.CommandName]bool, len(commands))
	for _, c := range commands {
		a.clientCommands[c] = true
	}
}

// SetLaravelAuthorization sets the Gate abilities and middleware names that
// definition follows from the arguments that take them.
func (a *Analyzer) SetLaravelAuthorization(authorization *frameworklaravel.Authorization) {
	a.authorization = authorization
}

func (a *Analyzer) SetLaravelRouteIndex(routeIndex *frameworklaravel.RouteIndex) {
	a.routes = routeIndex
}

func (a *Analyzer) SetViewResolver(resolver *frameworklaravel.Views) {
	a.views = resolver
}

func symbolLocation(sym *symbols.Symbol) *protocol.Location {
	if sym == nil || sym.URI == "" || symbols.IsBuiltin(sym) {
		return nil
	}
	return &protocol.Location{URI: sym.URI, Range: sym.Range}
}

// readFileFromDisk reads a file from disk given its URI.
func (a *Analyzer) readFileFromDisk(uri string) string {
	content, err := symbols.ReadURIText(uri)
	if err != nil {
		return ""
	}
	return content
}

// deduplicateLocations removes duplicate locations (same URI, line, character).
func deduplicateLocations(locs []protocol.Location) []protocol.Location {
	type key struct {
		uri   string
		sLine int
		sChar int
	}
	seen := make(map[key]bool, len(locs))
	var result []protocol.Location
	for _, loc := range locs {
		k := key{loc.URI, loc.Range.Start.Line, loc.Range.Start.Character}
		if !seen[k] {
			seen[k] = true
			result = append(result, loc)
		}
	}
	return result
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
