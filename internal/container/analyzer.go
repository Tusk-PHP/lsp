package container

import (
	"cmp"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/config"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	frameworkmagento "github.com/Tusk-PHP/lsp/internal/framework/magento"
	"github.com/Tusk-PHP/lsp/internal/framework/pest"
	frameworkshopware "github.com/Tusk-PHP/lsp/internal/framework/shopware"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

type ServiceBinding struct {
	Abstract      string
	Concrete      string
	Singleton     bool
	Source        string
	Tags          []string
	Alias         string
	DefinitionURI string
	Definition    textpos.Range
	// TypeArgs are the type arguments of a generic Concrete, such as the
	// model of a Sylius resource's repository.
	TypeArgs []string
	// Arguments are the services the configuration passes to Concrete's
	// constructor, by the parameter's position ("0") or name ("$repo").
	Arguments map[string]string
	// FirstArgument is the text a YAML definition passes Concrete's
	// constructor first, "" when that is a service, a parameter or nothing.
	FirstArgument string
}

type ContainerAnalyzer struct {
	view           atomic.Pointer[bindingSet]
	sourcesMu      sync.Mutex
	sources        map[string]source
	environment    string
	environmentSeq uint64
	seq            atomic.Uint64
	index          *symbols.Index
	rootPath       string
	framework      string

	// magentoDI is what a Magento project's di.xml files say (magento.go).
	magentoMu sync.Mutex
	magentoDI atomic.Pointer[frameworkmagento.DIConfig]
	// magentoLayouts is what its layout XML says about templates
	// (magento_layouts.go), loaded under magentoMu too.
	magentoLayouts atomic.Pointer[frameworkmagento.Layouts]

	// bundleDirs are the configuration folders of a Symfony app's bundles
	// (symfony_bundles.go), found on each Analyze.
	bundleDirs atomic.Pointer[[]bundleDir]

	// templateVar types the variables a WordPress template gets (SetTemplateVar).
	templateVar atomic.Pointer[func(r *resolve.Resolver, uri, name string) resolve.ResolvedType]
	// hookTypes types the parameters of WordPress hooks' callbacks
	// (SetHookTypes).
	hookTypes atomic.Pointer[wordpress.HookTypes]
	// pest knows what Pest binds its tests' closures to (SetPest).
	pest atomic.Pointer[pest.Bindings]

	// resourceDirs are the DependencyInjection folders of the app's
	// bundles, whose Configuration.php declares Sylius resources
	// (sylius_resources.go) and whose extension sets parameters, found with
	// bundleDirs.
	resourceDirs atomic.Pointer[[]string]
	// analyzed is set once Analyze has read the configuration.
	analyzed atomic.Bool

	// entities are a Shopware project's DAL entities, whose repositories
	// are services (shopware_entities.go); nil for any other framework.
	entities *frameworkshopware.Entities

	// drupalPlugins are a Drupal project's plugins, whose entity types'
	// storages the entity type manager gives (SetDrupalPlugins); nil for any
	// other framework.
	drupalPlugins *frameworkdrupal.Plugins
}

func NewContainerAnalyzer(index *symbols.Index, rootPath, framework string) *ContainerAnalyzer {
	ca := &ContainerAnalyzer{
		sources:   make(map[string]source),
		index:     index,
		rootPath:  rootPath,
		framework: framework,
	}
	ca.view.Store(newBindingSet(nil))
	if framework == "shopware" {
		ca.entities = frameworkshopware.NewEntities()
	}
	return ca
}

func (ca *ContainerAnalyzer) Framework() string {
	if ca == nil {
		return ""
	}
	return ca.framework
}

func (ca *ContainerAnalyzer) RootPath() string {
	if ca == nil {
		return ""
	}
	return ca.rootPath
}

func (ca *ContainerAnalyzer) ResolveDependency(typeName string) *ServiceBinding {
	return ca.withEntity(typeName, ca.view.Load().resolve(typeName, map[string]bool{}))
}

func (ca *ContainerAnalyzer) LookupBinding(name string) *ServiceBinding {
	return ca.withEntity(name, ca.view.Load().bindings[name])
}

// ResolveFacade checks whether classFQN is a Laravel Facade (extends
// Illuminate\Support\Facades\Facade), extracts the string returned by
// getFacadeAccessor(), and resolves it through the container bindings.
// Returns the concrete class FQN or "" if the class is not a facade or
// the accessor cannot be resolved.
func (ca *ContainerAnalyzer) ResolveFacade(classFQN string) string {
	// Check inheritance chain for the Facade base class
	chain := ca.index.GetInheritanceChain(classFQN)
	isFacade := false
	for _, parent := range chain {
		if parent == `Illuminate\Support\Facades\Facade` {
			isFacade = true
			break
		}
	}
	if !isFacade {
		return ""
	}

	// Find getFacadeAccessor method and extract its return string
	accessor := ca.extractFacadeAccessor(classFQN)
	if accessor == "" {
		return ""
	}

	// Resolve the accessor string through the container
	if binding := ca.ResolveDependency(accessor); binding != nil {
		return binding.Concrete
	}
	// The accessor might be a class FQN directly (some facades return a class name)
	if sym := ca.index.Lookup(accessor); sym != nil {
		return accessor
	}
	return ""
}

// extractFacadeAccessor reads the source of the getFacadeAccessor method on
// classFQN and returns the string literal it returns (e.g. "cache").
func (ca *ContainerAnalyzer) extractFacadeAccessor(classFQN string) string {
	members := ca.index.GetClassMembers(classFQN)
	for _, m := range members {
		if m.Name != "getFacadeAccessor" {
			continue
		}
		content, err := symbols.ReadURIText(m.URI)
		if err != nil {
			continue
		}
		return parseFacadeAccessorReturn(content, ca.index.GrammarOf(m.URI))
	}
	return ""
}

func parseFacadeAccessorReturn(source string, grammars phpparser.GrammarRange) string {
	accessor := ""
	ast.Walk(parser.ParseTreeIn(source, grammars), func(n ast.Node) bool {
		method, ok := n.(*ast.Method)
		if !ok || accessor != "" {
			return accessor == ""
		}
		if method.Name == nil || method.Body == nil || !token.EqualFold(method.Name.Bounds().Text(source), "getFacadeAccessor") {
			return false
		}
		for _, stmt := range method.Body.Stmts {
			if ret, ok := stmt.(*ast.Return); ok && ret.Value != nil {
				accessor, _ = ast.StringValue(ret.Value, source)
				break
			}
		}
		return false
	})
	return accessor
}

func (ca *ContainerAnalyzer) GetBindings() map[string]*ServiceBinding {
	bindings := maps.Clone(ca.view.Load().bindings)
	ca.addEntityBindings(bindings)
	return bindings
}

type InjectedDependency struct {
	ParamName        string
	TypeHint         string
	ResolvedConcrete string
	IsSingleton      bool
	// AutowireKind describes the source of #[Autowire] on this parameter.
	// Values: "service", "param", "env", or "" (none / type-hint autowire).
	AutowireKind string
	// AutowireValue holds the raw value from the #[Autowire(...)] attribute:
	// the service ID, parameter name (with optional % wrapping), or env var name.
	AutowireValue string
}

// AnalyzeConstructorInjection resolves constructor parameter types for classFQN
// through the container bindings. For Symfony projects it additionally parses
// #[Autowire(...)] attributes and uses them to override the resolution with the
// explicitly declared service, parameter, or env binding.
func (ca *ContainerAnalyzer) AnalyzeConstructorInjection(classFQN string) []InjectedDependency {
	sym := ca.index.Lookup(classFQN)
	if sym == nil {
		return nil
	}

	// For Symfony projects, fetch the source file to parse Autowire attributes.
	// The Autowire list is indexed by parameter position (0-based) so it is
	// independent of whether the AST parser correctly captures param names.
	var autowireList []autowireAttr
	if config.FeatureFramework(ca.framework) == "symfony" {
		if data, err := symbols.ReadURIText(sym.URI); err == nil {
			autowireList = constructorAutowire(data, sym.FQN, ca.index.GrammarOf(sym.URI))
		}
	}

	var deps []InjectedDependency
	for _, child := range sym.Children {
		if child.Kind != symbols.KindMethod || child.Name != "__construct" {
			continue
		}

		for idx, param := range child.Params {
			dep := InjectedDependency{ParamName: param.Name, TypeHint: param.Type.Text()}

			// Check for an explicit #[Autowire] at this parameter position.
			if idx < len(autowireList) && autowireList[idx].kind != "" {
				aw := autowireList[idx]
				dep.AutowireKind = aw.kind
				dep.AutowireValue = aw.value
				if aw.kind == "service" {
					// Resolve through the container bindings using the service ID.
					if binding := ca.ResolveDependency(aw.value); binding != nil {
						dep.ResolvedConcrete = binding.Concrete
						dep.IsSingleton = binding.Singleton
					} else {
						dep.ResolvedConcrete = aw.value
					}
				}
				// For "param" and "env" kinds there's no container binding; leave
				// ResolvedConcrete empty so callers can handle them specially.
			} else if binding := ca.ResolveDependency(param.Type.Text()); binding != nil {
				dep.ResolvedConcrete = binding.Concrete
				dep.IsSingleton = binding.Singleton
			}
			deps = append(deps, dep)
		}
	}
	return deps
}

type autowireAttr struct {
	kind  string
	value string
}

const autowireFQN = `Symfony\Component\DependencyInjection\Attribute\Autowire`

func constructorAutowire(source, classFQN string, grammars phpparser.GrammarRange) []autowireAttr {
	file := parser.ParseFileIn(source, grammars)
	for _, cls := range file.Classes {
		if !token.EqualFold(cls.FullName, classFQN) {
			continue
		}
		for _, method := range cls.Methods {
			if !token.EqualFold(method.Name, "__construct") {
				continue
			}
			attrs := make([]autowireAttr, len(method.Params))
			for i, param := range method.Params {
				attrs[i] = autowireOf(cls.Namespace, param.Attributes)
			}
			return attrs
		}
	}
	return nil
}

func autowireOf(ns *parser.NamespaceNode, attrs []parser.AttributeDef) autowireAttr {
	for _, attr := range attrs {
		if !token.EqualFold(ns.ResolveClassName(attr.Name), autowireFQN) {
			continue
		}
		for _, arg := range []struct {
			kind, name string
			position   int
		}{{"service", "service", 1}, {"param", "param", 4}, {"env", "env", 3}} {
			if value, ok := attr.Args.Get(arg.name, arg.position); ok {
				if str, ok := parser.StringLiteral(value); ok && str != "" {
					return autowireAttr{kind: arg.kind, value: str}
				}
			}
		}
		if value, ok := attr.Args.Get("value", 0); ok {
			if str, ok := parser.StringLiteral(value); ok && len(str) > 2 && strings.HasPrefix(str, "%") && strings.HasSuffix(str, "%") {
				return autowireAttr{kind: "param", value: str[1 : len(str)-1]}
			}
		}
	}
	return autowireAttr{}
}

func defaultBindings(framework string) []ServiceBinding {
	switch config.FeatureFramework(framework) {
	case "laravel":
		return laravelDefaults
	case "symfony":
		return symfonyDefaults
	}
	return nil
}

var laravelDefaults = []ServiceBinding{
	{Abstract: "Illuminate\\Contracts\\Auth\\Factory", Concrete: "Illuminate\\Auth\\AuthManager", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Cache\\Factory", Concrete: "Illuminate\\Cache\\CacheManager", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Config\\Repository", Concrete: "Illuminate\\Config\\Repository", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Container\\Container", Concrete: "Illuminate\\Container\\Container", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Events\\Dispatcher", Concrete: "Illuminate\\Events\\Dispatcher", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Filesystem\\Factory", Concrete: "Illuminate\\Filesystem\\FilesystemManager", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Http\\Kernel", Concrete: "App\\Http\\Kernel", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Mail\\Mailer", Concrete: "Illuminate\\Mail\\Mailer", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Queue\\Factory", Concrete: "Illuminate\\Queue\\QueueManager", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Routing\\ResponseFactory", Concrete: "Illuminate\\Routing\\ResponseFactory", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Routing\\UrlGenerator", Concrete: "Illuminate\\Routing\\UrlGenerator", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Session\\Session", Concrete: "Illuminate\\Session\\Store", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\Validation\\Factory", Concrete: "Illuminate\\Validation\\Factory", Singleton: true},
	{Abstract: "Illuminate\\Contracts\\View\\Factory", Concrete: "Illuminate\\View\\Factory", Singleton: true},
	{Abstract: "auth", Concrete: "Illuminate\\Auth\\AuthManager", Singleton: true},
	{Abstract: "cache", Concrete: "Illuminate\\Cache\\CacheManager", Singleton: true},
	{Abstract: "config", Concrete: "Illuminate\\Config\\Repository", Singleton: true},
	{Abstract: "db", Concrete: "Illuminate\\Database\\DatabaseManager", Singleton: true},
	{Abstract: "events", Concrete: "Illuminate\\Events\\Dispatcher", Singleton: true},
	{Abstract: "log", Concrete: "Illuminate\\Log\\LogManager", Singleton: true},
	{Abstract: "queue", Concrete: "Illuminate\\Queue\\QueueManager", Singleton: true},
	{Abstract: "request", Concrete: "Illuminate\\Http\\Request", Singleton: true},
	{Abstract: "router", Concrete: "Illuminate\\Routing\\Router", Singleton: true},
	{Abstract: "session", Concrete: "Illuminate\\Session\\SessionManager", Singleton: true},
	{Abstract: "view", Concrete: "Illuminate\\View\\Factory", Singleton: true},
}

func (ca *ContainerAnalyzer) parseLaravelProvider(path string, content string) providerBindings {
	var bindings providerBindings
	calls := newConfigCalls(content, ca.index.GrammarOf(symbols.PathToURI(path)))
	for _, call := range calls.named("bind", "singleton") {
		if len(call.args) == 0 || compactExpr(calls.text(call.owner)) != "$this->app" {
			continue
		}
		abstract := calls.serviceName(call.args[0].Value)
		if abstract == "" {
			continue
		}
		concrete := abstract
		if len(call.args) > 1 {
			concrete = cmp.Or(calls.serviceName(call.args[1].Value), abstract)
		}
		bindings = append(bindings, ServiceBinding{Abstract: abstract, Concrete: concrete, Singleton: token.EqualFold(call.method, "singleton"), Source: path})
	}
	return bindings
}

var symfonyDefaults = []ServiceBinding{
	{Abstract: "Symfony\\Component\\HttpFoundation\\RequestStack", Concrete: "Symfony\\Component\\HttpFoundation\\RequestStack", Singleton: true},
	{Abstract: "Symfony\\Component\\HttpKernel\\KernelInterface", Concrete: "App\\Kernel", Singleton: true},
	{Abstract: "Symfony\\Component\\Routing\\RouterInterface", Concrete: "Symfony\\Component\\Routing\\Router", Singleton: true},
	{Abstract: "Symfony\\Component\\EventDispatcher\\EventDispatcherInterface", Concrete: "Symfony\\Component\\EventDispatcher\\EventDispatcher", Singleton: true},
	{Abstract: "Psr\\Log\\LoggerInterface", Concrete: "Symfony\\Bridge\\Monolog\\Logger", Singleton: true},
	{Abstract: "Doctrine\\ORM\\EntityManagerInterface", Concrete: "Doctrine\\ORM\\EntityManager", Singleton: true},
	{Abstract: "Symfony\\Component\\Security\\Core\\Authorization\\AuthorizationCheckerInterface", Concrete: "Symfony\\Component\\Security\\Core\\Authorization\\AuthorizationChecker", Singleton: true},
	{Abstract: "Symfony\\Component\\Serializer\\SerializerInterface", Concrete: "Symfony\\Component\\Serializer\\Serializer", Singleton: true},
	{Abstract: "Symfony\\Component\\Validator\\Validator\\ValidatorInterface", Concrete: "Symfony\\Component\\Validator\\Validator\\RecursiveValidator", Singleton: true},
	{Abstract: "Symfony\\Component\\Mailer\\MailerInterface", Concrete: "Symfony\\Component\\Mailer\\Mailer", Singleton: true},
	{Abstract: "Symfony\\Component\\Messenger\\MessageBusInterface", Concrete: "Symfony\\Component\\Messenger\\MessageBus", Singleton: true},
	{Abstract: "Twig\\Environment", Concrete: "Twig\\Environment", Singleton: true},
}

func parseSymfonyServicesYAML(path, content string) []part {
	type section struct {
		when   when
		defs   serviceDefinitions
		params parameterDefinitions
	}
	var (
		sections         = []section{{}}
		at               = 0
		childIndent      = -1
		inServices       bool
		servicesIndent   = -1
		serviceIndent    = -1
		current          = -1
		currentIndent    int
		inTags           bool
		inArguments      bool
		inParameters     bool
		parametersIndent = -1
		parameterIndent  = -1
	)
	for lineNo, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		indent := leadingIndent(line)
		key, isMapping := parseYAMLMappingKey(trimmed)
		if inServices && indent <= servicesIndent {
			inServices = false
			current = -1
			inTags, inArguments = false, false
			serviceIndent = -1
		}
		if inParameters && indent <= parametersIndent {
			inParameters, parameterIndent = false, -1
		}
		if inParameters {
			if isMapping && (parameterIndent == -1 || indent == parameterIndent) {
				parameterIndent = indent
				name := normalizeYAMLScalar(key)
				if name != "" {
					value := yamlParameterValue(yamlMappingValue(trimmed))
					sections[at].params = append(sections[at].params, newParameter(path, name, value, textpos.Position{Line: lineNo, Character: indent}, len(key)))
				}
			}
			continue
		}
		if !inServices {
			switch {
			case !isMapping:
			case indent == 0:
				key = normalizeYAMLScalar(key)
				at = 0
				if env, ok := strings.CutPrefix(key, "when@"); ok {
					sections = append(sections, section{when: onlyIn(env)})
					at = len(sections) - 1
					childIndent = -1
					continue
				}
				inServices, servicesIndent = key == "services", 0
				inParameters, parametersIndent = key == "parameters", 0
			case at != 0 && (childIndent == -1 || indent == childIndent):
				childIndent = indent
				key = normalizeYAMLScalar(key)
				inServices, servicesIndent = key == "services", indent
				inParameters, parametersIndent = key == "parameters", indent
			}
			continue
		}
		defs := &sections[at].defs
		if isMapping && (serviceIndent == -1 || indent == serviceIndent) {
			current = -1
			inTags, inArguments = false, false
			if serviceIndent == -1 {
				serviceIndent = indent
			}
			currentIndent = indent
			serviceID := normalizeYAMLScalar(key)
			if !shouldTrackSymfonyServiceID(serviceID) {
				continue
			}
			def := serviceDefinition{id: serviceID, source: path, at: textpos.Position{Line: lineNo, Character: indent}}
			if target, ok := yamlServiceReference(yamlMappingValue(trimmed)); ok {
				def.setAlias(target)
			}
			*defs = append(*defs, def)
			current = len(*defs) - 1
			continue
		}
		if current < 0 || indent <= currentIndent {
			inTags = false
			continue
		}
		def := &(*defs)[current]

		if inTags && strings.HasPrefix(trimmed, "-") {
			item := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			if t, ok := yamlHandlerTag(item, textpos.Position{Line: lineNo, Character: indent}); ok {
				def.handlerTags = append(def.handlerTags, t)
			}
			def.tags = append(def.tags, normalizeYAMLScalar(item))
			continue
		}
		inTags = false
		if inArguments {
			inArguments = false
			if item, ok := strings.CutPrefix(trimmed, "- "); ok {
				def.firstArgument = yamlLiteral(item)
				continue
			}
		}

		if !isMapping {
			continue
		}
		value := yamlMappingValue(trimmed)
		switch key {
		case "class":
			def.class = value
		case "alias":
			def.setAlias(value)
		case "parent":
			def.parent = value
		case "decorates":
			def.decorates = value
		case "shared":
			def.sharing = sharingShared
			if value == "false" {
				def.sharing = sharingUnshared
			}
		case "arguments":
			inArguments = value == ""
			if list, ok := strings.CutPrefix(value, "["); ok {
				def.firstArgument = yamlLiteral(list[:strings.IndexAny(list+"]", ",]")])
			}
		case "tags":
			inTags = true
			if value != "" && value != "[]" {
				def.tags = append(def.tags, parseInlineYAMLList(value)...)
				if strings.Contains(value, frameworksymfony.HandlerTag) {
					// [messenger.message_handler] has no options to read; a
					// mapping inside the list isn't read.
					t := handlerTag{at: textpos.Position{Line: lineNo, Character: indent}, unknown: strings.Contains(value, "{")}
					def.handlerTags = append(def.handlerTags, t)
				}
			}
		}
	}
	parts := make([]part, 0, len(sections))
	for _, s := range sections {
		if len(s.defs) > 0 {
			parts = append(parts, part{phase: phaseSymfonyServicesYAML, when: s.when, contribution: s.defs})
		}
		if len(s.params) > 0 {
			parts = append(parts, part{phase: phaseSymfonyServicesYAML, when: s.when, contribution: s.params})
		}
		if tags := handlerTagsOf(path, s.defs); len(tags) > 0 {
			parts = append(parts, part{phase: phaseSymfonyServicesYAML, when: s.when, contribution: tags})
		}
	}
	return parts
}

type configCall struct {
	at     uint32
	nameAt uint32
	method string
	owner  ast.Expr
	args   []*ast.Arg
}

type configCalls struct {
	src   string
	file  *parser.FileNode
	tree  *ast.File
	lines ast.Lines
}

func newConfigCalls(content string, grammars phpparser.GrammarRange) configCalls {
	tree := parser.ParseTreeIn(content, grammars)
	return configCalls{src: content, file: parser.FileNodeOf(content, tree), tree: tree, lines: ast.NewLines(content)}
}

func (c configCalls) text(n ast.Node) string {
	return n.Bounds().Text(c.src)
}

func (c configCalls) named(methods ...string) []configCall {
	var calls []configCall
	ast.Walk(c.tree, func(n ast.Node) bool {
		call, ok := n.(*ast.MethodCall)
		if !ok || call.Args == nil {
			return true
		}
		name, ok := call.Name.(*ast.IdentifierExpr)
		if !ok {
			return true
		}
		method := c.text(name)
		if slices.ContainsFunc(methods, func(m string) bool { return token.EqualFold(m, method) }) {
			calls = append(calls, configCall{at: call.Start, nameAt: name.Start, method: method, owner: call.Object, args: call.Args.Args})
		}
		return true
	})
	return calls
}

func (c configCalls) serviceName(e ast.Expr) string {
	if e == nil {
		return ""
	}
	if value, ok := ast.StringValue(e, c.src); ok {
		return value
	}
	fetch, ok := e.(*ast.ClassConstFetch)
	if !ok || !token.EqualFold(c.text(fetch.Name), "class") {
		return ""
	}
	class, ok := fetch.Class.(*ast.ConstFetch)
	if !ok || class.Name == nil {
		return ""
	}
	line, col := c.lines.Position(class.Name.Start)
	return c.file.NamespaceAt(line, col).ResolveClassName(c.text(class.Name))
}

func (c configCalls) parameterBags() map[string]bool {
	bags := make(map[string]bool)
	ast.Walk(c.tree, func(n ast.Node) bool {
		assign, ok := n.(*ast.Assign)
		if !ok || assign.Op != token.Equals {
			return true
		}
		if _, isVariable := assign.Target.(*ast.Variable); isVariable && c.isParameterBag(assign.Value, nil) {
			bags[c.text(assign.Target)] = true
		}
		return true
	})
	return bags
}

func (c configCalls) isParameterBag(owner ast.Expr, bags map[string]bool) bool {
	switch owner := owner.(type) {
	case *ast.Variable:
		return bags[c.text(owner)]
	case *ast.MethodCall:
		name, ok := owner.Name.(*ast.IdentifierExpr)
		if !ok {
			return false
		}
		switch token.FoldName(c.text(name)) {
		case "parameters":
			return true
		case "set":
			return c.isParameterBag(owner.Object, bags)
		}
	}
	return false
}

func (c configCalls) position(n ast.Node) textpos.Position {
	line, col := c.lines.Position(n.Bounds().Start)
	return textpos.Position{Line: line, Character: col}
}

func compactExpr(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s)
}

func (c configCalls) argument(list *ast.ArgList, name string, position int) ast.Expr {
	if list == nil {
		return nil
	}
	for _, arg := range list.Args {
		if arg.Name != nil && c.text(arg.Name) == name {
			return arg.Value
		}
	}
	if position < len(list.Args) && list.Args[position].Name == nil && !list.Args[position].Unpack {
		return list.Args[position].Value
	}
	return nil
}

func (c configCalls) isNull(e ast.Expr) bool {
	fetch, ok := e.(*ast.ConstFetch)
	return ok && fetch.Name != nil && token.EqualFold(c.text(fetch.Name), "null")
}

func leadingIndent(s string) int {
	return len(s) - len(strings.TrimLeft(s, " \t"))
}

func parseYAMLMappingKey(trimmed string) (string, bool) {
	if trimmed == "" || strings.HasPrefix(trimmed, "-") {
		return "", false
	}
	idx := strings.Index(trimmed, ":")
	if idx <= 0 {
		return "", false
	}
	return strings.TrimSpace(trimmed[:idx]), true
}

func yamlMappingValue(trimmed string) string {
	return normalizeYAMLScalar(trimmed[strings.Index(trimmed, ":")+1:])
}

// yamlLiteral is a scalar's text, or "" for a reference to a service or a
// parameter.
func yamlLiteral(value string) string {
	value = normalizeYAMLScalar(value)
	if strings.HasPrefix(value, "@") || strings.Contains(value, "%") {
		return ""
	}
	return value
}

func yamlServiceReference(value string) (string, bool) {
	target, ok := strings.CutPrefix(value, "@")
	if !ok || target == "" || strings.HasPrefix(target, "@") || strings.HasPrefix(target, "?") {
		return "", false
	}
	return target, true
}

func normalizeYAMLScalar(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 0 && (s[0] == '\'' || s[0] == '"') {
		if decoded, ok := decodeYAMLQuotedScalar(s); ok {
			return decoded
		}
	}
	// Keep the best-effort value while a quoted scalar is incomplete or invalid.
	if idx := strings.Index(s, " #"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return strings.Trim(s, "'\"")
}

func shouldTrackSymfonyServiceID(serviceID string) bool {
	if serviceID == "" || strings.HasPrefix(serviceID, "_") {
		return false
	}
	if strings.HasSuffix(serviceID, "\\") {
		return false
	}
	return true
}

func parseInlineYAMLList(value string) []string {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
		return nil
	}
	value = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(value, "["), "]"))
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	items := make([]string, 0, len(parts))
	for _, part := range parts {
		item := normalizeYAMLScalar(part)
		if item != "" {
			items = append(items, item)
		}
	}
	sort.Strings(items)
	return items
}
