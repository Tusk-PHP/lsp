package completion

import (
	"sort"
	"strings"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/container"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	frameworkshopware "github.com/Tusk-PHP/lsp/internal/framework/shopware"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/models"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

type Provider struct {
	index               *symbols.Index
	container           *container.ContainerAnalyzer
	engine              *resolve.Engine
	framework           string
	arrayResolver       *models.FrameworkArrayResolver
	routes              *frameworklaravel.RouteIndex
	authorization       *frameworklaravel.Authorization
	views               *frameworklaravel.Views
	translations        *frameworklaravel.TranslationResolver
	envKeys             *frameworklaravel.EnvKeys
	symfonyTranslations *frameworksymfony.TranslationResolver
	symfonyCommands     *frameworksymfony.CommandIndex
	symfonyTemplates    *frameworksymfony.Templates
	twigTypes           *frameworksymfony.TwigTypes
	livewireViews       *livewire.Views
	symfonyForms        *frameworksymfony.FormTypes
	symfonyBundles      *frameworksymfony.BundleCatalog
	shopwareConfig      *frameworkshopware.ConfigKeys
	drupalHooks         *frameworkdrupal.Hooks
	wordpressHooks      *frameworkwordpress.Hooks
	wordpressThemes     *frameworkwordpress.Themes
	wordpressAssets     *frameworkwordpress.Assets
	drupalPlugins       *frameworkdrupal.Plugins
	drupalRoutes        *frameworkdrupal.Routes
	validation          *frameworklaravel.ValidationRules
	// lazyDocumentation and lazyDetail leave those properties of member
	// items to completionItem/resolve, for clients that ask for them later.
	lazyDocumentation, lazyDetail bool
	// aliasStyle is how a class is imported when its short name is already
	// in use in the file (`autoImport.aliasStyle`).
	aliasStyle atomic.Pointer[string]
}

func NewProvider(index *symbols.Index, ca *container.ContainerAnalyzer, framework string) *Provider {
	return &Provider{index: index, container: ca, engine: container.NewEngine(index, ca), framework: framework}
}

// Resolver starts a request on completion's resolver, for the providers
// that type the same expressions.
func (p *Provider) Resolver() *resolve.Resolver {
	return p.engine.Resolver()
}

// SetArrayResolver sets the framework array resolver for config/request/model key completion.
func (p *Provider) SetArrayResolver(resolver *models.FrameworkArrayResolver) {
	p.arrayResolver = resolver
}

func (p *Provider) SetViewResolver(resolver *frameworklaravel.Views) {
	p.views = resolver
}

// SetLaravelAuthorization sets the Gate abilities and middleware names
// offered in the arguments that take them.
func (p *Provider) SetLaravelAuthorization(authorization *frameworklaravel.Authorization) {
	p.authorization = authorization
}

func (p *Provider) SetLaravelRouteIndex(routeIndex *frameworklaravel.RouteIndex) {
	p.routes = routeIndex
}

func (p *Provider) SetTranslationResolver(resolver *frameworklaravel.TranslationResolver) {
	p.translations = resolver
}

func (p *Provider) SetEnvKeys(keys *frameworklaravel.EnvKeys) {
	p.envKeys = keys
}

func (p *Provider) SetSymfonyTranslationResolver(resolver *frameworksymfony.TranslationResolver) {
	p.symfonyTranslations = resolver
}

// SetSymfonyForms gives completion the options of the form types, for the
// keys of an options array.
func (p *Provider) SetSymfonyForms(forms *frameworksymfony.FormTypes) {
	p.symfonyForms = forms
}

// SetSymfonyTemplates gives completion the project's Twig templates, for
// the names render() and #[Template] take.
func (p *Provider) SetSymfonyTemplates(templates *frameworksymfony.Templates) {
	p.symfonyTemplates = templates
}

// SetSymfonyCommands gives completion the project's console commands, for
// the name argument of a console application's find(), get() and has().
func (p *Provider) SetSymfonyCommands(commands *frameworksymfony.CommandIndex) {
	p.symfonyCommands = commands
}

// SetShopwareConfig gives completion the settings a Shopware project's
// config.xml files declare, for the key SystemConfigService takes.
func (p *Provider) SetShopwareConfig(keys *frameworkshopware.ConfigKeys) {
	p.shopwareConfig = keys
}

// SetSymfonyBundles gives completion the routes the app imports from its
// bundles, for route names.
func (p *Provider) SetSymfonyBundles(bundles *frameworksymfony.BundleCatalog) {
	p.symfonyBundles = bundles
}

// sanitizeCompletions is the authoritative post-processing step applied to every
// GetCompletions result. It performs two operations:
//
//  1. (M1) Filters out any item whose Label is empty — these are invalid LSP
//     items that some editors surface as blank entries.
//
//  2. (M2) Sorts the slice deterministically so that two identical calls on the
//     same input always produce byte-identical results. The sort key hierarchy
//     preserves the intended priority bucketing already encoded in SortText
//     (e.g., "0"–"5" prefixes) and then breaks ties alphabetically:
//     primary: SortText, secondary: Label, tertiary: Kind (numeric), quaternary: Detail.
func sanitizeCompletions(items []protocol.CompletionItem) []protocol.CompletionItem {
	// M1 — filter empty labels
	filtered := items[:0]
	for _, item := range items {
		if item.Label != "" {
			filtered = append(filtered, item)
		}
	}
	// M2 — deterministic sort
	sort.SliceStable(filtered, func(i, j int) bool {
		a, b := filtered[i], filtered[j]
		if a.SortText != b.SortText {
			return a.SortText < b.SortText
		}
		if a.Label != b.Label {
			return a.Label < b.Label
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Detail < b.Detail
	})
	return filtered
}

func (p *Provider) GetCompletions(uri, source string, pos protocol.Position) []protocol.CompletionItem {
	r := p.engine.ResolverFor(uri, source)
	lines := r.Lines(source)
	line := resolve.LineAt(lines, pos.Line)
	prefix := ""
	if pos.Character <= len(line) {
		prefix = line[:pos.Character]
	}
	doc := sourcectx.IndexedDocument(p.index, uri, source)
	ctx := doc.At(pos)
	if ctx == nil {
		return nil
	}
	file := ctx.File
	arg, inArg := ctx.CallArg()
	if inArg && p.framework == "laravel" && p.views != nil {
		if viewCtx, ok := frameworklaravel.ViewNameArg(arg); ok {
			return sanitizeCompletions(p.completeLaravelViews(viewCtx))
		}
	}
	if inArg && p.framework == "laravel" && frameworklaravel.IsLivewireNameArg(arg) {
		return p.completeLivewireNames(arg.Partial, pos)
	}
	if inArg && p.framework == "laravel" && livewire.IsEventArg(p.index, arg, func(e ast.Expr) []string { return r.NodeType(file, e).ClassNames() }) {
		return p.completeLivewireEvents(arg.Partial, pos)
	}
	if !inArg && p.framework == "laravel" {
		if attribute, ok := ctx.AttributeArg(); ok {
			if livewire.IsListenerArg(attribute, func(name string) string { return r.ResolveClassName(name, file) }) {
				return p.completeLivewireEvents(attribute.Partial, pos)
			}
			if viewCtx, ok := frameworklaravel.LayoutViewArg(attribute, func(name string) string { return r.ResolveClassName(name, file) }); ok && p.views != nil {
				return sanitizeCompletions(p.completeLaravelViews(viewCtx))
			}
		}
	}
	if inArg && p.framework == "laravel" && p.envKeys != nil {
		if envCtx, ok := frameworklaravel.EnvKeyArg(arg, p.index, file); ok {
			return sanitizeCompletions(p.completeEnvKeys(envCtx, pos))
		}
	}
	if class, method := ctx.ScopeMethod(); ctx.InString && p.validation.MayHoldRules(doc.Tokens(), source, class, method) {
		if items, ok := p.completeValidationRules(source, pos, file); ok {
			return sanitizeCompletions(items)
		}
	}
	if hook, ok := p.drupalHookArg(r, ctx); ok {
		return sanitizeCompletions(p.completeDrupalHooks(hook))
	}
	if name, ok := p.wordpressHooks.NameArg(arg); ok {
		return sanitizeCompletions(p.completeWordPressHooks(name, pos))
	}
	if template, ok := p.wordpressThemes.TemplateArg(arg); ok {
		return sanitizeCompletions(p.completeWordPressTemplates(uri, template, pos))
	}
	if handle, ok := p.wordpressAssets.HandleArg(arg); ok {
		return sanitizeCompletions(p.completeWordPressAssets(handle, pos))
	}
	if name, ok := p.drupalPlugins.NameAt(r, p.index, ctx.File, ctx.Offset, p.container.ServiceArgument); ok {
		return sanitizeCompletions(p.completeDrupalPlugins(name, uri, pos))
	}
	if name, ok := p.drupalRoutes.NameAt(r, p.index, ctx.File, ctx.Offset); ok {
		return sanitizeCompletions(p.completeDrupalRoutes(name.Partial, uri, pos))
	}
	rk := newNameRanker(file.Namespace, file.Uses)

	switch ctx.AccessKind {
	case sourcectx.AccessStatic:
		items := p.completeStaticAccess(r, source, pos, file, ctx.Member.Call)
		return sanitizeCompletions(filterByPrefix(items, ctx.Member.Filter))
	case sourcectx.AccessInstance, sourcectx.AccessNullsafe:
		items := p.completeMemberAccess(r, source, pos, file, ctx.Member.Call)
		return sanitizeCompletions(filterByPrefix(items, ctx.Member.Filter))
	}
	if slot, ok := ctx.NameSlot(); ok {
		switch slot.Kind {
		case ast.NamePipe:
			return sanitizeCompletions(p.completePipe(rk))
		case ast.NameAttribute:
			return sanitizeCompletions(p.completeAttribute(slot.Partial, rk, file, ctx.NewUse))
		case ast.NameNew:
			return sanitizeCompletions(p.completeNew(slot.Partial, rk, file, ctx.NewUse))
		case ast.NameUse:
			return sanitizeCompletions(p.completeUse(slot.Partial, rk))
		}
	}
	if inArg && isBuilderArg(arg) {
		if items := p.completeBuilderArg(r, arg, file); items != nil {
			return sanitizeCompletions(items)
		}
	}
	if dim, ok := ctx.StringDim(); ok {
		return sanitizeCompletions(p.completeArrayKeys(r, file, dim))
	}
	if inArg {
		if configPath, partial, quote, ok := configArgContext(arg); ok {
			return sanitizeCompletions(p.completeConfigKeys(configPath, partial, quote))
		}
		if p.framework == "laravel" && p.routes != nil && frameworklaravel.IsRouteNameArg(arg) {
			return sanitizeCompletions(p.completeLaravelRouteNames(arg.Partial, arg.Quote))
		}
		if p.framework == "laravel" && p.translations != nil {
			if txCtx, ok := frameworklaravel.TranslationKeyArg(arg); ok {
				return sanitizeCompletions(p.completeLaravelTranslations(txCtx))
			}
		}
		if p.framework == "laravel" && p.authorization != nil {
			if name, ok := frameworklaravel.AuthNameArg(r, p.index, file, arg); ok {
				return sanitizeCompletions(p.completeAuthNames(name, pos))
			}
		}
		if p.framework == "laravel" && frameworklaravel.FilamentFieldArg(r, file, arg) {
			return sanitizeCompletions(p.completeFilamentFields(r, uri, source, file, arg, pos))
		}
	}
	if inArg && p.shopwareConfig != nil {
		receiverType := func(e ast.Expr) string { return resolve.PlainTypeName(r.NodeType(file, e)) }
		if keyCtx, ok := frameworkshopware.ConfigKeyArg(p.index, arg, receiverType); ok {
			return sanitizeCompletions(p.completeShopwareConfigKeys(keyCtx, pos))
		}
	}
	if entities := p.container.ShopwareEntities(); inArg && entities != nil {
		if path, ok := frameworkshopware.FieldPathArg(r, entities, file, arg); ok {
			return sanitizeCompletions(completeShopwareFields(entities, path, pos))
		}
	}
	if config.FeatureFramework(p.framework) == "symfony" && inArg {
		if frameworksymfony.IsRouteNameArg(arg) {
			return sanitizeCompletions(p.completeSymfonyRouteNames(arg.Partial, arg.Quote))
		}
		if p.symfonyCommands != nil && frameworksymfony.IsCommandNameArg(arg) &&
			frameworksymfony.IsConsoleApplication(p.index, resolve.PlainTypeName(r.NodeType(file, arg.Receiver))) {
			return sanitizeCompletions(p.completeSymfonyCommandNames(arg.Partial, arg.Quote))
		}
		if p.symfonyTranslations != nil {
			if txCtx, ok := frameworksymfony.TranslationKeyArg(arg); ok {
				return sanitizeCompletions(p.completeSymfonyTranslations(txCtx))
			}
		}
	}
	if config.FeatureFramework(p.framework) == "symfony" && p.symfonyForms != nil {
		if keyArg, ok := ctx.ArrayKeyArg(); ok {
			receiverType := func(e ast.Expr) string { return resolve.PlainTypeName(r.NodeType(file, e)) }
			if formType, ok := frameworksymfony.FormOptionsArg(p.index, keyArg, receiverType, func(name string) string { return r.ResolveClassName(name, file) }); ok {
				// A type whose options can't be read leaves the array to the
				// other completions.
				if items := p.completeSymfonyFormOptions(formType, keyArg, pos); len(items) > 0 {
					return sanitizeCompletions(items)
				}
			}
		}
	}
	if config.FeatureFramework(p.framework) == "symfony" {
		parameterArg, ok := arg, inArg
		if !ok {
			parameterArg, ok = ctx.AttributeArg()
		}
		if ok {
			receiverType := func(e ast.Expr) string { return resolve.PlainTypeName(r.NodeType(file, e)) }
			if paramCtx, ok := frameworksymfony.ParameterArg(p.index, parameterArg, receiverType); ok {
				return sanitizeCompletions(p.completeSymfonyParameters(paramCtx, pos))
			}
			if p.symfonyTemplates != nil &&
				frameworksymfony.TemplateNameArg(p.index, parameterArg, receiverType, func(name string) string { return r.ResolveClassName(name, file) }) {
				return sanitizeCompletions(p.completeSymfonyTemplates(parameterArg.Partial, pos))
			}
		}
	}
	if inArg && isContainerArg(arg, source) {
		return sanitizeCompletions(p.completeContainerResolve(source, arg.Partial, arg.Quote, file, rk))
	}
	// Variables in scope: `$` or `$na`
	if typed, ok := typedVariablePrefix(prefix); ok {
		return sanitizeCompletions(p.completeVariables(r, typed, lines, pos, file))
	}
	// Detect namespace path typing (contains \)
	search := extractLastWord(prefix)
	if strings.Contains(search, "\\") {
		return sanitizeCompletions(p.completeNamespacePath(search, rk))
	}
	items := p.completeGlobal(prefix, rk, file, ctx.NewUse)
	// Add $this if inside a class method
	lastWord := ""
	if w := strings.Fields(strings.TrimSpace(prefix)); len(w) > 0 {
		lastWord = w[len(w)-1]
	}
	if lastWord == "" || strings.HasPrefix("$this", strings.ToLower(lastWord)) { // not a PHP name
		if file != nil {
			if resolve.FindEnclosingClass(file, pos) != "" || boundThis(r, lines, pos, file) {
				items = append(items, protocol.CompletionItem{
					Label:    "$this",
					Kind:     protocol.CompletionItemKindVariable,
					Detail:   "Current object instance",
					SortText: rankKey(rankMember, 0, "$this"),
				})
			}
		}
	}
	return sanitizeCompletions(items)
}

// SetAutoImportAliasStyle sets how a class is imported when its short name
// is already in use in the file: "suffix" (the default), "prefix" or
// "fullyQualified".
func (p *Provider) SetAutoImportAliasStyle(style string) {
	style = normalizeAliasStyle(style)
	p.aliasStyle.Store(&style)
}

func (p *Provider) autoImportAliasStyle() string {
	if style := p.aliasStyle.Load(); style != nil {
		return *style
	}
	return normalizeAliasStyle("")
}

// SetLazyResolve leaves the documentation and/or the detail of member items
// to ResolveCompletionItem. Only for clients that resolve those properties:
// others would never see them.
func (p *Provider) SetLazyResolve(documentation, detail bool) {
	p.lazyDocumentation, p.lazyDetail = documentation, detail
}

func filterByPrefix(items []protocol.CompletionItem, prefix string) []protocol.CompletionItem {
	if prefix == "" {
		return items
	}
	lp := token.FoldName(prefix)
	var filtered []protocol.CompletionItem
	for _, item := range items {
		if strings.HasPrefix(token.FoldName(item.Label), lp) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func extractLastWord(prefix string) string {
	trimmed := strings.TrimSpace(prefix)
	words := strings.Fields(trimmed)
	if len(words) == 0 {
		return ""
	}
	return words[len(words)-1]
}
