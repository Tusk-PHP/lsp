package container

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/framework/pest"
	"github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/types"
	"github.com/Tusk-PHP/parser/token"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/framework/magento"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

var (
	ResolvingFunctions = []string{"app", "resolve"}
	ResolvingMethods   = []string{"get", "make"}
)

const (
	configBinding    = "config"
	configRepository = `Illuminate\Config\Repository`
)

// containerTypes are the types whose get and make resolve from the
// container; get or make on any other class is that class's own method.
var containerTypes = []string{
	`Illuminate\Contracts\Container\Container`,
	`Illuminate\Container\Container`,
	`Illuminate\Foundation\Application`,
	`Psr\Container\ContainerInterface`,
	`Symfony\Component\DependencyInjection\ContainerInterface`,
	magento.ObjectManager,
}

type Abstract struct {
	Name  string
	Class bool
}

func NewEngine(index *symbols.Index, ca *ContainerAnalyzer) *resolve.Engine {
	e := resolve.NewEngine(index)
	if ca != nil {
		e.ContainerCall = ca.CallType
		e.ForwardedType = ca.ForwardedType
		if tests := ca.pest.Load(); tests != nil {
			e.ClosureThis = tests.ClosureThis
		}
		if config.FeatureFramework(ca.framework) == "symfony" {
			e.InjectedProperty = ca.injectedProperty
		}
		if ca.framework == "magento" {
			e.Preferences = ca.preferences
			e.TemplateVar = ca.magentoTemplateVar
		}
		if ca.framework == "laravel" {
			e.ClosureParam = laravel.FilamentClosureParam
		}
		if ca.framework == "wordpress" {
			e.GlobalType = wordpress.GlobalType
			if fn := ca.templateVar.Load(); fn != nil {
				e.TemplateVar = *fn
			}
			if types := ca.hookTypes.Load(); types != nil {
				e.ClosureParam = types.ClosureParam
				e.CallbackParam = types.CallbackParam
			}
		}
	}
	return e
}

func (ca *ContainerAnalyzer) CallType(r *resolve.Resolver, src string, file *parser.FileNode, call ast.Expr) (resolve.ResolvedType, bool) {
	if cfg, ok := laravel.ParseConfigCall(src, call); ok {
		return ca.configType(cfg)
	}
	if storage, ok := ca.drupalPlugins.StorageType(r, ca.index, src, file, call); ok {
		return storage, true
	}
	if !ca.ResolvesFromContainer(r, src, file, call) {
		return resolve.ResolvedType{}, false
	}
	args := resolvingArgs(src, call)
	abstract, ok := AbstractOf(r, src, file, args.Args[0].Value)
	if !ok {
		return resolve.ResolvedType{}, false
	}
	return ca.entryType(abstract.Name)
}

// entryType is what the container gives for the id or class name; empty with
// ok set for a binding whose class isn't known.
func (ca *ContainerAnalyzer) entryType(name string) (rt resolve.ResolvedType, ok bool) {
	if binding := ca.ResolveDependency(name); binding != nil {
		if binding.Concrete == binding.Abstract && !ca.isClass(binding.Concrete) {
			return resolve.ResolvedType{}, true
		}
		return bindingType(binding), true
	}
	if ca.isClass(name) {
		return resolve.ResolvedType{FQN: name}, true
	}
	return resolve.ResolvedType{}, false
}

// ForwardedType is what the container gives for id when a method or function
// hands it over by calling name on owner, or the function name when owner is
// empty (resolve.Engine.ForwardedType). Unlike a call typed where it's
// written, the receiver has to be known to be a container: the method may
// just as well ask a registry of its own.
func (ca *ContainerAnalyzer) ForwardedType(owner resolve.ResolvedType, name, id string) (resolve.ResolvedType, bool) {
	named := func(n string) bool { return token.EqualFold(n, name) }
	var asks bool
	switch {
	case owner.IsEmpty():
		asks = slices.ContainsFunc(ResolvingFunctions, named)
	case named(drupal.ServiceMethod):
		asks = token.EqualFold(owner.FQN, drupal.ServiceClass)
	default:
		asks = slices.ContainsFunc(ResolvingMethods, named) && ca.isContainerType(owner)
	}
	if !asks {
		return resolve.ResolvedType{}, false
	}
	return ca.entryType(id)
}

// bindingType is the type a binding resolves to: its class, with its type
// arguments.
func bindingType(binding *ServiceBinding) resolve.ResolvedType {
	rt := resolve.ResolvedType{FQN: binding.Concrete}
	for _, arg := range binding.TypeArgs {
		rt.Params = append(rt.Params, resolve.TypeOf(types.Share(arg)))
	}
	return rt
}

// ResolvingArgs gives the arguments of a call that resolves a service from
// the container: app() and resolve(), get() and make() on what may be the
// container, and Drupal's \Drupal::service().
func ResolvingArgs(src string, call ast.Expr) *ast.ArgList {
	switch n := call.(type) {
	case *ast.Call:
		if slices.Contains(ResolvingFunctions, ast.FunctionName(src, n)) {
			return n.Args
		}
	case *ast.MethodCall:
		if slices.Contains(ResolvingMethods, ast.MethodName(src, n)) {
			return n.Args
		}
	case *ast.StaticCall:
		if drupal.IsServiceCall(src, n) {
			return n.Args
		}
	}
	return nil
}

// resolvingArgs is ResolvingArgs, and gives the arguments of a create() too:
// only on Magento's object manager does that resolve from the container.
func resolvingArgs(src string, call ast.Expr) *ast.ArgList {
	if m, ok := call.(*ast.MethodCall); ok && ast.MethodName(src, m) == magento.CreateMethod {
		return m.Args
	}
	return ResolvingArgs(src, call)
}

// ResolvesFromContainer reports whether call resolves a service from the
// container: resolvingArgs gives its arguments, it has one, and a get() or
// make() is called on what may be the container, or a create() on Magento's
// object manager.
func (ca *ContainerAnalyzer) ResolvesFromContainer(r *resolve.Resolver, src string, file *parser.FileNode, call ast.Expr) bool {
	args := resolvingArgs(src, call)
	if args == nil || len(args.Args) == 0 {
		return false
	}
	m, ok := call.(*ast.MethodCall)
	if !ok {
		return true
	}
	receiver := r.ReceiverNodeType(file, m.Object)
	if ast.MethodName(src, m) == magento.CreateMethod {
		return ca.isObjectManager(receiver)
	}
	return ca.mayBeContainer(receiver)
}

// mayBeContainer reports whether a receiver of type rt may be the
// container: its type is unknown, or a part of it is a container type, a
// class that implements one, or a class the index doesn't know. In Drupal,
// where get() on an entity, a field list or a config object is everywhere
// and their names are often service ids too ('settings', 'path', 'state'),
// only a container type or a class that implements one is.
func (ca *ContainerAnalyzer) mayBeContainer(rt resolve.ResolvedType) bool {
	if ca.isDrupal() {
		return ca.isContainerType(rt)
	}
	if rt.IsEmpty() {
		return true
	}
	for _, part := range rt.Parts() {
		fqn := part.BaseFQN()
		switch token.FoldName(fqn) {
		case "", "mixed", "object":
			return true
		}
		if ca.index.Lookup(fqn) == nil {
			return true
		}
		for _, container := range containerTypes {
			if ca.index.IsSubtypeOf(fqn, container) {
				return true
			}
		}
	}
	return false
}

// isContainerType reports whether a part of rt is a container type or a
// class the index knows implements one.
func (ca *ContainerAnalyzer) isContainerType(rt resolve.ResolvedType) bool {
	for _, part := range rt.Parts() {
		fqn := strings.TrimPrefix(part.BaseFQN(), `\`)
		if slices.ContainsFunc(containerTypes, func(c string) bool { return token.EqualFold(c, fqn) }) {
			return true
		}
		if fqn == "" || ca.index.Lookup(fqn) == nil {
			continue
		}
		for _, container := range containerTypes {
			if ca.index.IsSubtypeOf(fqn, container) {
				return true
			}
		}
	}
	return false
}

// isObjectManager reports whether a part of rt is Magento's object manager.
func (ca *ContainerAnalyzer) isObjectManager(rt resolve.ResolvedType) bool {
	return slices.ContainsFunc(rt.Parts(), func(part resolve.ResolvedType) bool {
		return ca.index.IsSubtypeOf(part.BaseFQN(), magento.ObjectManager)
	})
}

func (ca *ContainerAnalyzer) isClass(name string) bool {
	sym := ca.index.Lookup(name)
	return sym != nil && sym.IsClassLike()
}

func (ca *ContainerAnalyzer) configType(cfg laravel.ConfigCall) (resolve.ResolvedType, bool) {
	if !cfg.Repository {
		return resolve.ResolvedType{}, true
	}
	if binding := ca.ResolveDependency(configBinding); binding != nil {
		return resolve.ResolvedType{FQN: binding.Concrete}, true
	}
	return resolve.ResolvedType{FQN: configRepository}, true
}

func AbstractOf(r *resolve.Resolver, src string, file *parser.FileNode, e ast.Expr) (Abstract, bool) {
	if value, ok := ast.StringValue(e, src); ok {
		return Abstract{Name: value}, value != ""
	}
	fetch, ok := e.(*ast.ClassConstFetch)
	if !ok || !token.EqualFold(fetch.Name.Bounds().Text(src), "class") {
		return Abstract{}, false
	}
	class, ok := fetch.Class.(*ast.ConstFetch)
	if !ok {
		return Abstract{}, false
	}
	return Abstract{Name: r.ResolveClassNameLoose(class.Bounds().Text(src), file), Class: true}, true
}

// SetPest sets what knows the test case Pest binds a test's closures to
// (resolve.Engine.ClosureThis), for the engines made after.
func (ca *ContainerAnalyzer) SetPest(bindings *pest.Bindings) {
	ca.pest.Store(bindings)
}

// SetHookTypes sets what types the parameters of WordPress hooks' callbacks
// (resolve.Engine's ClosureParam and CallbackParam), for the engines made
// after.
func (ca *ContainerAnalyzer) SetHookTypes(types *wordpress.HookTypes) {
	ca.hookTypes.Store(types)
}

// SetTemplateVar sets what types the variables a template gets from what
// renders it (resolve.Engine.TemplateVar), for the engines made after.
func (ca *ContainerAnalyzer) SetTemplateVar(fn func(r *resolve.Resolver, uri, name string) resolve.ResolvedType) {
	if ca != nil {
		ca.templateVar.Store(&fn)
	}
}
