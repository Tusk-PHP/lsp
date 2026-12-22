package container

import (
	"github.com/Tusk-PHP/lsp/internal/config"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// A Drupal site's container is read from core's and every extension's
// *.services.yml with the Symfony YAML reader, and from the hook classes
// Drupal 11.1 registers on its own (framework/drupal lists the files).
//
// What a service is at runtime isn't always its definition's class: a
// decorator replaces it, and a service provider's alter() may give it
// another class, depending on which modules are enabled, which only the
// database knows. Such a service isn't typed, and an id that names a class
// or interface and refers to one is typed as that class or interface, which
// whatever replaces the service still is. The entity type manager is typed
// as its interface too, as most code that loads entities starts from it.

// SetDrupalPlugins gives the container a Drupal project's plugins, which type
// the storages the entity type manager gives. It is called before the first
// request.
func (ca *ContainerAnalyzer) SetDrupalPlugins(plugins *frameworkdrupal.Plugins) {
	ca.drupalPlugins = plugins
}

func (ca *ContainerAnalyzer) isDrupal() bool {
	return ca.framework == "drupal"
}

// drupalFiles lists the files a Drupal site's container is read from, with
// the phase each is read at.
func (ca *ContainerAnalyzer) drupalFiles() []sourceFile {
	found := frameworkdrupal.ContainerFiles(ca.rootPath)
	files := make([]sourceFile, 0, len(found.Services)+len(found.Hooks)+len(found.Providers))
	for _, path := range found.Services {
		files = append(files, sourceFile{path, phaseDrupalServices})
	}
	for _, path := range found.Hooks {
		files = append(files, sourceFile{path, phaseDrupalHook})
	}
	for _, path := range found.Providers {
		files = append(files, sourceFile{path, phaseDrupalProvider})
	}
	return files
}

// drupalPhaseOf is the phase a changed file of a Drupal site is read at.
func drupalPhaseOf(path string) (sourcePhase, bool) {
	switch {
	case frameworkdrupal.IsServicesFile(path):
		return phaseDrupalServices, true
	case frameworkdrupal.IsHookFile(path):
		return phaseDrupalHook, true
	case frameworkdrupal.IsServiceProviderFile(path):
		return phaseDrupalProvider, true
	}
	return 0, false
}

// parseDrupalServices reads a services file as Symfony's YAML reader does.
func parseDrupalServices(path, content string) []part {
	parts := parseSymfonyServicesYAML(path, content)
	for i := range parts {
		parts[i].phase = phaseDrupalServices
	}
	return parts
}

// parseDrupalHooks registers the classes of a hook file as services named
// by their class, as Drupal's autowiring of src/Hook does. A service the
// YAML defines under the same name keeps its definition.
func (ca *ContainerAnalyzer) parseDrupalHooks(path, content string) []part {
	uri := symbols.PathToURI(path)
	calls := newConfigCalls(content, ca.index.GrammarOf(uri))
	bindings := make(classBindings, 0, len(calls.file.Classes))
	for _, cls := range calls.file.Classes {
		bindings = append(bindings, ServiceBinding{Abstract: cls.FullName, Concrete: cls.FullName, Singleton: true, Source: path, DefinitionURI: uri})
	}
	if len(bindings) == 0 {
		return nil
	}
	return []part{{phase: phaseDrupalHook, contribution: bindings}}
}

// IsConfigYAML reports whether uri is a YAML file the container of a
// project of framework is configured in, where service references and
// parameters complete and navigate: a Symfony config file, or a Drupal
// services file.
func IsConfigYAML(framework, uri string) bool {
	switch config.FeatureFramework(framework) {
	case "symfony":
		return frameworksymfony.IsConfigYAML(uri)
	case "drupal":
		return frameworkdrupal.IsServicesYAML(uri)
	}
	return false
}

// alteredServices are the services a Drupal service provider replaces or
// gives another class.
type alteredServices []string

func (ids alteredServices) apply(set *bindingSet) {
	for _, id := range ids {
		set.altered[id] = true
	}
}

// definitionChangers are the methods of a service definition that change
// what the service is.
var definitionChangers = []string{"setClass", "setFactory", "setSynthetic"}

// parseDrupalProvider reads which services a service provider changes:
// those whose definition it gives another class or factory, fetched with
// getDefinition() or findDefinition() (chained, or through a variable), and
// those it registers, sets, aliases or decorates by id. An id that isn't a
// string literal can't be known and is skipped.
func (ca *ContainerAnalyzer) parseDrupalProvider(path, content string) []part {
	calls := newConfigCalls(content, ca.index.GrammarOf(symbols.PathToURI(path)))
	vars := calls.definitionVariables()
	var ids alteredServices
	for _, call := range calls.named(definitionChangers...) {
		ids = append(ids, calls.definitionIDs(call.owner, vars)...)
	}
	for _, call := range calls.named("register", "setDefinition", "setAlias", "setDecoratedService") {
		if len(call.args) == 0 {
			continue
		}
		if id, ok := ast.StringValue(call.args[0].Value, calls.src); ok && id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return []part{{phase: phaseDrupalProvider, contribution: ids}}
}

// definitionVariables maps each variable assigned a service's definition
// to the ids of the definitions assigned to it.
func (c configCalls) definitionVariables() map[string][]string {
	vars := make(map[string][]string)
	ast.Walk(c.tree, func(n ast.Node) bool {
		assign, ok := n.(*ast.Assign)
		if !ok {
			return true
		}
		if v, ok := assign.Target.(*ast.Variable); ok {
			name := c.text(v)
			vars[name] = append(vars[name], c.definitionIDs(assign.Value, nil)...)
		}
		return true
	})
	return vars
}

// definitionIDs are the ids of the service definitions e may be: a
// getDefinition() or findDefinition() call with a literal id, a call chained
// on one, or a variable assigned one.
func (c configCalls) definitionIDs(e ast.Expr, vars map[string][]string) []string {
	for {
		switch n := e.(type) {
		case *ast.MethodCall:
			method := ast.MethodName(c.src, n)
			if token.EqualFold(method, "getDefinition") || token.EqualFold(method, "findDefinition") {
				if n.Args == nil || len(n.Args.Args) == 0 {
					return nil
				}
				if id, ok := ast.StringValue(n.Args.Args[0].Value, c.src); ok && id != "" {
					return []string{id}
				}
				return nil
			}
			e = n.Object
		case *ast.Variable:
			return vars[c.text(n)]
		default:
			return nil
		}
	}
}

// forgetAlteredClasses leaves the services something other than their
// definition changes untyped, and resolves an id that names a class or
// interface and is an alias of one as that class or interface.
func (set *bindingSet) forgetAlteredClasses() {
	if len(set.altered) == 0 {
		return
	}
	for id, b := range set.bindings {
		if !set.reachesAltered(id) {
			continue
		}
		switch {
		case b.Alias != "" && isClassName(id):
			// Resolved as itself, not through the alias.
			b.Concrete, b.Alias = id, ""
		case id == frameworkdrupal.EntityTypeManagerService:
			b.Concrete = frameworkdrupal.EntityTypeManagerInterface
		default:
			b.Concrete = ""
		}
		b.TypeArgs = nil
	}
}

// reachesAltered reports whether id, or a service its aliases lead to, is
// altered.
func (set *bindingSet) reachesAltered(id string) bool {
	seen := make(map[string]bool)
	for id != "" && !seen[id] {
		if set.altered[id] {
			return true
		}
		seen[id] = true
		b := set.bindings[id]
		if b == nil {
			return false
		}
		id = b.Alias
	}
	return false
}

// ServiceArgument is the text the service e fetches from the container is
// built with first (see ServiceBinding.FirstArgument), or "" when e fetches
// none by a literal id. A Drupal plugin manager that serves several types is
// given the type that way.
func (ca *ContainerAnalyzer) ServiceArgument(src string, e ast.Expr) string {
	args := ResolvingArgs(src, e)
	if ca == nil || args == nil || len(args.Args) == 0 {
		return ""
	}
	id, ok := ast.StringValue(args.Args[0].Value, src)
	if !ok {
		return ""
	}
	binding := ca.ResolveDependency(id)
	if binding == nil {
		return ""
	}
	return binding.FirstArgument
}
