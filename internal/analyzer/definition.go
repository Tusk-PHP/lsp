package analyzer

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/container"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	frameworkshopware "github.com/Tusk-PHP/lsp/internal/framework/shopware"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// DefinitionResult is the extended return shape from FindDefinitionWithManual.
// When ExternalManualURL is non-empty, the caller should treat this as
// "open this URL in an external browser" — Location will be nil. When
// ExternalManualURL is empty, Location is the standard go-to-definition
// target (which itself may be nil if no target was resolved).
//
// The two fields are mutually exclusive: at most one is populated per call.
type DefinitionResult struct {
	Location          *protocol.Location
	ExternalManualURL string
}

func (a *Analyzer) FindDefinition(uri, source string, pos protocol.Position) *protocol.Location {
	return a.resolveDefinitionSymbol(a.engine.ResolverFor(uri, source), uri, source, pos).loc
}

// declaredInSource swaps a property that no code declares for the method of
// the same name, if the class has one. An ide-helper @property-read $tags in a
// class docblock only describes an Eloquent relation's property; tags() is
// what declares it in the code.
// Only go to definition does this: hover and types keep the property, whose
// type is the one the access has.
func declaredInSource(r *resolve.Resolver, owner resolve.ResolvedType, word string, member *symbols.Symbol) *symbols.Symbol {
	if member.Kind != symbols.KindProperty || !member.IsVirtual() {
		return member
	}
	if method := r.FindAccessedMember(owner.BaseFQN(), word, resolve.CallAccess); method != nil && method.Kind == symbols.KindMethod {
		return method
	}
	return member
}

// classKeywordFQN returns the class that self, static or parent stands for at
// the cursor (in any letter case), or "" when word isn't one of them or there
// is no enclosing class. A word after -> or :: is a member, never the keyword.
func (a *Analyzer) classKeywordFQN(r *resolve.Resolver, word string, ctx *sourcectx.CursorContext) string {
	if ctx == nil || ctx.AccessKind != sourcectx.AccessNone || ctx.EnclosingFQN == "" {
		return ""
	}
	switch token.FoldName(word) {
	case "self", "static":
		return ctx.EnclosingFQN
	case "parent":
		if chain := r.Index.GetInheritanceChain(ctx.EnclosingFQN); len(chain) > 0 {
			return chain[0]
		}
	}
	return ""
}

// FindDefinitionWithManual is like FindDefinition but, when openManualEnabled
// is true and the resolved symbol is a built-in (functions, classes, members),
// returns an ExternalManualURL pointing at the php.net manual page instead of
// a Location. When openManualEnabled is false, the behavior is identical to
// FindDefinition: builtins resolve to nil and project symbols return a
// Location as usual.
//
// locale is forwarded to symbols.PHPManualURL. Empty string is fine —
// the URL builder falls back to "en".
func (a *Analyzer) FindDefinitionWithManual(uri, source string, pos protocol.Position, openManualEnabled bool, locale string) DefinitionResult {
	target := a.resolveDefinitionSymbol(a.engine.ResolverFor(uri, source), uri, source, pos)
	if !openManualEnabled || target.sym == nil || !symbols.IsBuiltin(target.sym) {
		return DefinitionResult{Location: target.loc}
	}
	return DefinitionResult{ExternalManualURL: symbols.PHPManualURL(target.sym, target.owner, locale)}
}

// FindDeclaration returns where the symbol at pos is first declared: for a
// member reached through a class, or named in its own declaration, the
// interface, parent class or trait member it implements or overrides
// (symbols.Index.Prototype); for anything else, or a member nothing above
// declares, its definition.
func (a *Analyzer) FindDeclaration(uri, source string, pos protocol.Position) *protocol.Location {
	r := a.engine.ResolverFor(uri, source)
	target := a.resolveDefinitionSymbol(r, uri, source, pos)
	if target.receiver == "" {
		return target.loc
	}
	if declared := symbolLocation(r.Index.Prototype(target.receiver, target.sym)); declared != nil {
		return declared
	}
	return target.loc
}

// definitionTarget is what the cursor names: the symbol, and for a member the
// class that declares it and the class it was reached through, or declared in
// when the cursor is on its declaration. receiver is empty for a symbol found
// by its name alone, which may be any member of that name. loc is where
// the symbol is, nil for a builtin (symbolLocation filters them out) or for
// nothing resolved; callers telling the two apart inspect sym.
type definitionTarget struct {
	sym      *symbols.Symbol
	owner    *symbols.Symbol
	receiver string
	loc      *protocol.Location
}

// resolveDefinitionSymbol resolves the symbol at the cursor position.
func (a *Analyzer) resolveDefinitionSymbol(r *resolve.Resolver, uri, source string, pos protocol.Position) definitionTarget {
	ctx := sourcectx.Analyze(a.index, uri, source, pos)
	if ctx == nil {
		return definitionTarget{}
	}
	if l, named := a.drupalRouteDefinition(r, ctx); named {
		return definitionTarget{loc: l}
	}
	if l := a.frameworkDefinition(r, ctx); l != nil {
		return definitionTarget{loc: l}
	}
	if l := a.filamentFieldDefinition(r, uri, source, ctx); l != nil {
		return definitionTarget{loc: l}
	}
	return a.symbolTarget(r, uri, source, ctx)
}

func (a *Analyzer) frameworkDefinition(r *resolve.Resolver, ctx *sourcectx.CursorContext) *protocol.Location {
	if l := a.symfonyFormOptionDefinition(r, ctx); l != nil {
		return l
	}
	if l := a.drupalHookDefinition(r, ctx); l != nil {
		return l
	}
	if l := a.wordpressHookDefinition(ctx); l != nil {
		return l
	}
	if l := a.wordpressTemplateDefinition(ctx); l != nil {
		return l
	}
	if l := a.wordpressAssetDefinition(ctx); l != nil {
		return l
	}
	if l := a.drupalPluginDefinition(r, ctx); l != nil {
		return l
	}
	if arg, ok := ctx.CallArg(); ok {
		if l := a.definitionForCallArg(r, arg, ctx.File); l != nil {
			return l
		}
	} else if arg, ok := ctx.AttributeArg(); ok && config.FeatureFramework(a.framework) == "symfony" {
		if l := a.symfonyParameterDefinition(r, arg, ctx.File); l != nil {
			return l
		}
		if l := a.symfonyTemplateDefinition(r, arg, ctx.File); l != nil {
			return l
		}
		if l := a.autowireServiceDefinition(arg); l != nil {
			return l
		}
	} else if ok && a.framework == "laravel" && a.views != nil {
		if layout, ok := frameworklaravel.LayoutViewArg(arg, func(name string) string { return r.ResolveClassName(name, ctx.File) }); ok {
			if uri, ok := a.views.ViewURI(layout.Name); ok {
				return &protocol.Location{URI: uri}
			}
		}
	}
	if a.framework == "laravel" && a.views != nil {
		if name, ok := frameworklaravel.ViewNameProperty(ctx.File, ctx.Offset); ok {
			if uri, ok := a.views.ViewURI(name); ok {
				return &protocol.Location{URI: uri}
			}
		}
	}
	if a.container != nil {
		if l := a.definitionForContainerArg(r, ctx, false); l != nil {
			return l
		}
	}
	return nil
}

func (a *Analyzer) symbolTarget(r *resolve.Resolver, uri, source string, ctx *sourcectx.CursorContext) definitionTarget {
	pos, file := ctx.Position, ctx.File
	word := ctx.SymbolText
	if word == "" {
		return definitionTarget{}
	}

	// Handle $variable → go to its type definition. After `::` a $name is a
	// static property (self::$cache), found with the other members below.
	if strings.HasPrefix(word, "$") && ctx.AccessKind != sourcectx.AccessStatic {
		return definitionTarget{loc: a.definitionForVariable(r, word, source, pos, file)}
	}

	// self, static and parent go to the class they stand for.
	if fqn := a.classKeywordFQN(r, word, ctx); fqn != "" {
		if s := r.Index.Lookup(fqn); s != nil {
			return definitionTarget{sym: s, loc: symbolLocation(s)}
		}
		return definitionTarget{}
	}

	if ctx.Callback != nil {
		owner, method := callbackMethod(r, &ctx.NameContext)
		if method == nil {
			return definitionTarget{}
		}
		return definitionTarget{sym: method, owner: r.Index.Lookup(method.ParentFQN), receiver: owner.BaseFQN(), loc: symbolLocation(method)}
	}

	// Check for -> or :: access (method/property on a class)
	if ctx.AccessKind != sourcectx.AccessNone {
		owner := ctx.ReceiverType(r, source)
		classFQN := owner.BaseFQN()
		if classFQN == "" {
			return definitionTarget{}
		}
		if member := r.AccessedMemberOn(owner, word, ctx.MemberAccess()); member != nil {
			member = declaredInSource(r, owner, word, member)
			// Owner is the *declaring* class (member.ParentFQN), not the
			// receiver — that's how php.net documents methods/properties:
			// ReflectionMethod::getParameters lives at
			// reflectionfunctionabstract.getparameters.php.
			ownerFQN := member.ParentFQN
			if ownerFQN == "" {
				ownerFQN = classFQN
			}
			ownerSym := r.Index.Lookup(ownerFQN)
			return definitionTarget{sym: member, owner: ownerSym, receiver: classFQN, loc: symbolLocation(member)}
		}
		return definitionTarget{}
	}

	if member := r.Index.MemberDeclaredAt(uri, pos, word); member != nil {
		return definitionTarget{sym: member, owner: r.Index.Lookup(member.ParentFQN), receiver: member.ParentFQN, loc: symbolLocation(member)}
	}
	if ctx.FunctionCall {
		fn := r.CalledFunction(word, file.NamespaceAt(pos.Line, pos.Character))
		return definitionTarget{sym: fn, loc: symbolLocation(fn)}
	}

	best, ok := ctx.Constant(r)
	if !ok {
		best = ctx.MentionedSymbol(r)
	}
	return definitionTarget{sym: best, loc: symbolLocation(best)}
}

func (a *Analyzer) definitionForCallArg(r *resolve.Resolver, arg ast.CallArg, file *parser.FileNode) *protocol.Location {
	if arg.Value != ast.ArgString || arg.Text == "" {
		return nil
	}
	if a.framework == "laravel" && a.routes != nil && frameworklaravel.IsRouteNameArg(arg) {
		if route := a.routes.Find(arg.Text); route != nil {
			return &protocol.Location{URI: route.URI, Range: route.Range}
		}
	}
	if ctx, ok := frameworklaravel.ViewNameArg(arg); ok && a.framework == "laravel" && a.views != nil {
		if uri, ok := a.views.ViewURI(ctx.Name); ok {
			return &protocol.Location{URI: uri}
		}
	}
	if a.framework == "laravel" && frameworklaravel.IsLivewireNameArg(arg) {
		return a.livewireNameDefinition(arg.Text)
	}
	if ctx, ok := frameworklaravel.TranslationKeyArg(arg); ok && a.translations != nil {
		if l := translationLocation(a.translations.Definition(ctx.Key)); l != nil {
			return l
		}
	}
	if a.framework == "laravel" && a.arrayResolver != nil && frameworklaravel.IsConfigKeyArg(arg) {
		if def, ok := a.arrayResolver.ConfigDefinition(arg.Text); ok {
			return &protocol.Location{URI: def.URI, Range: def.Range}
		}
		return nil
	}
	if a.framework == "laravel" && a.envKeys != nil {
		if env, ok := frameworklaravel.EnvKeyArg(arg, a.index, file); ok {
			return envKeyLocation(a.envKeys.Definition(env.Key))
		}
	}
	if a.framework == "laravel" && a.authorization != nil {
		if name, ok := frameworklaravel.AuthNameArg(r, a.index, file, arg); ok {
			return a.authNameDefinition(r, file, name)
		}
	}
	if a.shopwareConfig != nil {
		if ctx, ok := frameworkshopware.ConfigKeyArg(a.index, arg, func(e ast.Expr) []string { return r.NodeType(file, e).ClassNames() }); ok {
			if field := a.shopwareConfig.Find(ctx.Key); field != nil {
				return &protocol.Location{URI: field.URI, Range: field.Range}
			}
			return nil
		}
	}
	if entities := a.container.ShopwareEntities(); entities != nil {
		if path, ok := frameworkshopware.FieldPathArg(r, entities, file, arg); ok {
			if uri, at, ok := path.Declaration(); ok {
				return &protocol.Location{URI: uri, Range: at}
			}
			return nil
		}
	}
	if config.FeatureFramework(a.framework) == "symfony" {
		return a.symfonyCallArgDefinition(r, arg, file)
	}
	return nil
}

func (a *Analyzer) symfonyCallArgDefinition(r *resolve.Resolver, arg ast.CallArg, file *parser.FileNode) *protocol.Location {
	if frameworksymfony.IsRouteNameArg(arg) {
		if route := frameworksymfony.FindRoute(a.index, a.symfonyBundles, arg.Text); route != nil {
			return &protocol.Location{URI: route.URI, Range: route.DeclRange}
		}
	}
	if a.symfonyCommands != nil && frameworksymfony.IsCommandNameArg(arg) {
		if cmd := a.symfonyCommands.Find(arg.Text); cmd != nil &&
			frameworksymfony.IsConsoleApplication(a.index, r.NodeType(file, arg.Receiver).ClassNames()) {
			return &protocol.Location{URI: cmd.URI, Range: cmd.Range}
		}
	}
	if ctx, ok := frameworksymfony.TranslationKeyArg(arg); ok && a.symfonyTranslations != nil {
		if ctx.Domain != "" {
			return symfonyTranslationLocation(a.symfonyTranslations.DefinitionInDomain(ctx.Key, ctx.Domain))
		}
		return symfonyTranslationLocation(a.symfonyTranslations.Definition(ctx.Key))
	}
	if l := a.symfonyParameterDefinition(r, arg, file); l != nil {
		return l
	}
	return a.symfonyTemplateDefinition(r, arg, file)
}

// symfonyFormOptionDefinition is where the form type of an options array
// defines the option whose key the cursor is on, or nil.
func (a *Analyzer) symfonyFormOptionDefinition(r *resolve.Resolver, ctx *sourcectx.CursorContext) *protocol.Location {
	if a.symfonyForms == nil || config.FeatureFramework(a.framework) != "symfony" {
		return nil
	}
	arg, ok := ctx.ArrayKeyArg()
	if !ok || arg.Value != ast.ArgString {
		return nil
	}
	file := ctx.File
	receiverClasses := func(e ast.Expr) []string { return r.NodeType(file, e).ClassNames() }
	formType, ok := frameworksymfony.FormOptionsArg(a.index, arg, receiverClasses, func(name string) string { return r.ResolveClassName(name, file) })
	if !ok {
		return nil
	}
	for _, option := range a.symfonyForms.Options(formType) {
		if option.Name == arg.Text {
			return &protocol.Location{URI: option.URI, Range: option.Range}
		}
	}
	return nil
}

// symfonyTemplateDefinition is the Twig template a template name argument
// names, or nil.
func (a *Analyzer) symfonyTemplateDefinition(r *resolve.Resolver, arg ast.CallArg, file *parser.FileNode) *protocol.Location {
	if a.symfonyTemplates == nil {
		return nil
	}
	receiverClasses := func(e ast.Expr) []string { return r.NodeType(file, e).ClassNames() }
	if !frameworksymfony.TemplateNameArg(a.index, arg, receiverClasses, func(name string) string { return r.ResolveClassName(name, file) }) {
		return nil
	}
	if template := a.symfonyTemplates.Find(arg.Text); template != nil {
		return &protocol.Location{URI: template.URI}
	}
	return nil
}

// FindYAMLDefinition answers go-to-definition in a YAML document: in a
// Symfony config file or a Drupal services file, the service it references
// with `@…`, or the container parameter or env key it references in `%…%`;
// in a Drupal routing or links file, the route, class or method a value names.
func (a *Analyzer) FindYAMLDefinition(uri, source string, pos protocol.Position) *protocol.Location {
	if a.drupalRoutes != nil {
		if ref, ok := frameworkdrupal.YAMLReferenceAt(uri, source, pos); ok {
			return a.drupalReferenceDefinition(ref)
		}
	}
	if !container.IsConfigYAML(a.framework, uri) {
		return nil
	}
	if ref, ok := frameworksymfony.YAMLServiceIn(source, pos); ok {
		return a.serviceLocation(ref.Name)
	}
	ctx, ok := frameworksymfony.YAMLParameterIn(source, pos)
	if !ok {
		return nil
	}
	return a.parameterLocation(ctx)
}

// symfonyParameterDefinition is where the container parameter or env key a
// parameter argument names is defined, or nil.
func (a *Analyzer) symfonyParameterDefinition(r *resolve.Resolver, arg ast.CallArg, file *parser.FileNode) *protocol.Location {
	if arg.Value != ast.ArgString {
		return nil
	}
	ctx, ok := frameworksymfony.ParameterArg(a.index, arg, func(e ast.Expr) []string { return r.NodeType(file, e).ClassNames() })
	if !ok {
		return nil
	}
	return a.parameterLocation(ctx)
}

// autowireServiceDefinition is where the service #[Autowire] names is
// defined: its configuration, or for a Shopware repository the entity's
// definition.
func (a *Analyzer) autowireServiceDefinition(arg ast.CallArg) *protocol.Location {
	id, ok := frameworksymfony.AutowireService(arg)
	if !ok || a.container == nil {
		return nil
	}
	if binding := a.container.LookupBinding(id); binding != nil && binding.DefinitionURI != "" {
		return &protocol.Location{URI: binding.DefinitionURI, Range: binding.Definition}
	}
	return nil
}

// parameterLocation is where the container parameter or env key ctx names
// is defined, or nil.
func (a *Analyzer) parameterLocation(ctx *frameworksymfony.ParameterContext) *protocol.Location {
	if ctx.Name == "" {
		return nil
	}
	if ctx.Kind == frameworksymfony.ParameterEnv {
		return envKeyLocation(a.envKeys.Definition(ctx.Name))
	}
	if param := a.container.Parameter(ctx.Name); param != nil {
		return &protocol.Location{URI: param.DefinitionURI, Range: param.Definition}
	}
	return nil
}

// definitionForVariable resolves a $variable to its type's definition.
func (a *Analyzer) definitionForVariable(r *resolve.Resolver, varName string, source string, pos protocol.Position, file *parser.FileNode) *protocol.Location {
	if file == nil {
		return nil
	}
	// A variable that may hold several values goes to the first class of them.
	for _, name := range r.ResolveVariableTypeTyped(varName, r.Lines(source), pos, file).ClassNames() {
		if sym := a.index.Lookup(name); sym != nil {
			return symbolLocation(sym)
		}
	}
	return nil
}

func (a *Analyzer) definitionForContainerArg(r *resolve.Resolver, ctx *sourcectx.CursorContext, preferType bool) *protocol.Location {
	file := ctx.File
	call, args := ast.CallAt(file.Tree, ctx.Offset)
	if call == nil || len(args.Args) == 0 || !a.container.ResolvesFromContainer(r, file.Source, file, call) {
		return nil
	}
	first := args.Args[0].Value
	if span := first.Bounds(); ctx.Offset < span.Start || ctx.Offset > span.End {
		return nil
	}
	abstract, ok := container.AbstractOf(r, file.Source, file, first)
	if !ok {
		return nil
	}
	if !preferType && !abstract.Class {
		if binding := a.container.LookupBinding(abstract.Name); binding != nil && binding.DefinitionURI != "" {
			return &protocol.Location{URI: binding.DefinitionURI, Range: binding.Definition}
		}
	}
	if binding := a.container.ResolveDependency(abstract.Name); binding != nil {
		if sym := a.index.Lookup(binding.Concrete); sym != nil {
			return symbolLocation(sym)
		}
	}
	return symbolLocation(a.index.Lookup(abstract.Name))
}

// translationLocation is where a Laravel translation entry is defined, or nil.
func translationLocation(entry *frameworklaravel.TranslationEntry) *protocol.Location {
	if entry == nil {
		return nil
	}
	return &protocol.Location{URI: entry.URI, Range: entry.Range}
}

// envKeyLocation is where a dotenv file assigns an env key, or nil.
func envKeyLocation(def *frameworklaravel.EnvDefinition) *protocol.Location {
	if def == nil {
		return nil
	}
	return &protocol.Location{URI: def.URI, Range: def.Range}
}

// symfonyTranslationLocation is where a Symfony translation entry is
// defined, or nil.
func symfonyTranslationLocation(entry *frameworksymfony.TranslationEntry) *protocol.Location {
	if entry == nil {
		return nil
	}
	return &protocol.Location{URI: entry.URI, Range: entry.Range}
}

func singleLocation(loc *protocol.Location) []protocol.Location {
	if loc == nil {
		return nil
	}
	return []protocol.Location{*loc}
}

func (a *Analyzer) FindTypeDefinition(uri, source string, pos protocol.Position) []protocol.Location {
	r := a.engine.ResolverFor(uri, source)
	ctx := sourcectx.Analyze(a.index, uri, source, pos)
	if ctx == nil {
		return nil
	}
	word := ctx.SymbolText
	if word == "" {
		return nil
	}

	file := ctx.File

	if a.container != nil {
		if loc := a.definitionForContainerArg(r, ctx, true); loc != nil {
			return singleLocation(loc)
		}
	}

	if strings.HasPrefix(word, "$") {
		return a.locationsForType(r, r.ResolveVariableTypeTyped(word, r.Lines(source), pos, file), file)
	}

	if ctx.AccessKind != sourcectx.AccessNone {
		owner := ctx.ReceiverType(r, source)
		if owner.BaseFQN() == "" {
			return nil
		}
		if member := r.AccessedMemberOn(owner, word, ctx.MemberAccess()); member != nil {
			return a.locationsForMemberType(r, member, file)
		}
		return nil
	}

	sym := a.resolveSymbolAt(r, ctx.Name(), source)
	if sym == nil {
		return nil
	}

	switch sym.Kind {
	case symbols.KindProperty, symbols.KindMethod:
		return a.locationsForMemberType(r, sym, file)
	case symbols.KindClass, symbols.KindInterface, symbols.KindTrait, symbols.KindEnum:
		return singleLocation(symbolLocation(sym))
	default:
		return nil
	}
}

func (a *Analyzer) locationsForMemberType(r *resolve.Resolver, member *symbols.Symbol, file *parser.FileNode) []protocol.Location {
	return a.locationsForType(r, resolve.ResolvedType{FQN: r.MemberType(member, file)}, file)
}

// locationsForType is where the first class of a type is declared: a union's
// first one that has a place to go to.
func (a *Analyzer) locationsForType(r *resolve.Resolver, rt resolve.ResolvedType, file *parser.FileNode) []protocol.Location {
	for _, part := range classParts(rt) {
		name := part.FQN
		if !part.Qualified {
			name = r.ResolveClassName(name, file)
		}
		if loc := symbolLocation(a.index.Lookup(name)); loc != nil {
			return singleLocation(loc)
		}
	}
	return nil
}

// classParts are the parts of a type that are classes.
func classParts(rt resolve.ResolvedType) []resolve.ResolvedType {
	var parts []resolve.ResolvedType
	for _, part := range rt.Parts() {
		if len(part.Intersection) > 0 {
			for _, both := range part.Intersection {
				parts = append(parts, classParts(both)...)
			}
		} else if part.FQN != "" && !symbols.IsPHPBuiltinType(part.FQN) {
			parts = append(parts, part)
		}
	}
	return parts
}
