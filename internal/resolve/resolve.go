// Package resolve provides shared PHP symbol resolution utilities used by
// completion, hover, and analyzer packages. Consolidates duplicated logic
// for class name resolution, enclosing scope detection, member lookup,
// and text helpers.
package resolve

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

// maxResolveDepth is the maximum re-entrancy depth for ResolveVariableType and
// ResolveVariableTypeTyped. Each call increments the counter; if the counter
// exceeds this bound the call returns an empty result immediately to break the
// cycle. A bound of 32 is far above any real method-chain depth (typical chains
// are 2–8 hops) but safely below the goroutine stack limit.
const maxResolveDepth = 32

// Engine holds what resolution keeps between requests: the index, the hooks
// that wire it to other providers, and the caches. A provider builds one
// Engine and starts each request with Engine.Resolver. It is safe for
// concurrent use.
type Engine struct {
	Index *symbols.Index
	// ContainerCall, when set, types a call the project's container answers,
	// such as app('request') or $container->get(Foo::class); src is the
	// source call's offsets are in. ok is false when it isn't such a call; an
	// empty type with ok set is one that gives a value rather than an object.
	ContainerCall func(r *Resolver, src string, file *parser.FileNode, call ast.Expr) (rt ResolvedType, ok bool)
	// ForwardedType, when set, gives what the project's container gives for
	// the service id when a method or function hands it over
	// (container_forwards.go): name is the method called on owner, or the
	// function called when owner is empty. ok is false when that isn't the
	// container, or it doesn't know the id.
	ForwardedType func(owner ResolvedType, name, id string) (rt ResolvedType, ok bool)
	// Preferences, when set, gives the classes the project's container
	// hands out for an interface, the most likely first, such as a Magento
	// di.xml <preference>. A member the interface doesn't declare is looked
	// up on them: code written against RequestInterface calls isAjax(),
	// which only the preferred Request\Http has.
	Preferences func(fqn string) []string

	// GlobalType, when set, gives the PHPDoc type of a global variable the
	// project's framework sets up, such as WordPress's `$wpdb`, by its name
	// with the `$`; "" when it sets up no such global. Names in it are
	// fully qualified. It types a variable a `global` statement brings in,
	// while nothing has assigned to it since.
	GlobalType func(name string) string

	// TemplateVar, when set, types a variable a template file gets from
	// whatever renders it, such as the `$order` WooCommerce's
	// wc_get_template() extracts from its arguments: uri is the template's,
	// name the variable's with its `$`. It is asked only about a variable
	// read in the file's own scope that the file never assigns, and only
	// through a Resolver started with ResolverFor, which knows the file's
	// URI.
	TemplateVar func(r *Resolver, uri, name string) ResolvedType

	// ClosureParam, when set, types a closure parameter declared without a
	// type that the call the closure is passed to doesn't type either: a
	// framework that injects parameters by name, such as Filament's $record
	// and $get, knows them. It returns the empty type when it doesn't.
	ClosureParam func(r *Resolver, site ClosureParamSite) ResolvedType

	// ClosureThis, when set, gives what `$this` is in a closure a framework
	// binds to an object, as Pest does with its tests' and their test case. It
	// wins over the callee's @param-closure-this. It is asked only through a
	// Resolver that knows the file's URI (ResolverFor), and returns the empty
	// type when it doesn't know.
	ClosureThis func(r *Resolver, site ClosureThisSite) ResolvedType

	// CallbackParam, when set, types a parameter declared without a type of
	// a function or method that a framework calls, such as one added to a
	// WordPress hook. It returns the empty type when it doesn't know.
	CallbackParam func(r *Resolver, site CallbackParamSite) ResolvedType

	// InjectedProperty, when set, types a property the project's container
	// fills with a service it knows more about than the property's declared
	// type says, such as a Shopware repository that #[Autowire] or the
	// service configuration passes to the constructor: EntityRepository
	// declared, EntityRepository<ProductCollection> injected. ok is false
	// when it doesn't know; it must stay cheap, as every property read on
	// an object asks it.
	InjectedProperty func(r *Resolver, property *symbols.Symbol) (rt ResolvedType, ok bool)

	// files holds the recently used files' lines, scopes and remembered
	// answers, since one request asks about many variables of a file.
	files fileCache

	// parsed caches docblocks and written types by their text.
	parsed parseCache
}

// Resolver resolves types for one request. It carries that request's
// recursion guard (depth, the keys in progress and the count of cuts) without
// locks, so it belongs to the goroutine that runs the request and is never
// shared or kept after it.
type Resolver struct {
	*Engine
	// Index is the engine's, or the view of it the request's file has
	// (symbols.Index.In), where its own classes are the ones it declares.
	Index  *symbols.Index
	depth  int
	active map[string]bool
	cuts   int
	file   *fileState
	lines  []string
	// uri and uriSource name the file the request is on and its text, when
	// it was started with ResolverFor.
	uri, uriSource string
	// uriFile is the last file uriOf compared with uriSource, and uriIsFile
	// whether it was that one.
	uriFile   *fileState
	uriIsFile bool
}

// NewEngine returns an Engine over index with no hooks set.
func NewEngine(index *symbols.Index) *Engine {
	return &Engine{Index: index}
}

// Resolver starts a request: a Resolver sharing e's index, hooks and caches,
// with a guard of its own.
func (e *Engine) Resolver() *Resolver {
	return &Resolver{Engine: e, Index: e.Index}
}

// ResolverFor starts a request on the file at uri whose text is source,
// for answers that depend on where the file is, such as the variables a
// template gets (TemplateVar).
func (e *Engine) ResolverFor(uri, source string) *Resolver {
	return &Resolver{Engine: e, Index: e.Index.In(uri), uri: uri, uriSource: source}
}

// ResolverSeeing starts a request on index, a view of e's.
func (e *Engine) ResolverSeeing(index *symbols.Index) *Resolver {
	return &Resolver{Engine: e, Index: index}
}

// Fork starts a Resolver for another goroutine of r's request: on the
// same engine and file as r, with a guard of its own.
func (r *Resolver) Fork() *Resolver {
	return &Resolver{Engine: r.Engine, Index: r.Index, uri: r.uri, uriSource: r.uriSource}
}

// NewResolver returns a Resolver for one request over a new Engine on index,
// for callers that resolve once and keep no caches.
func NewResolver(index *symbols.Index) *Resolver {
	return NewEngine(index).Resolver()
}

func (r *Resolver) enterResolution(key string) (func(), bool) {
	return r.enterGuard(key, true)
}

// enterGuard is enterResolution; a cut counts as one (cuts) only when
// counted is set, for a caller that expects the cycle and handles it.
func (r *Resolver) enterGuard(key string, counted bool) (func(), bool) {
	if r.depth >= maxResolveDepth || r.active[key] {
		if counted || !r.active[key] {
			r.cuts++
		}
		return nil, false
	}
	if r.active == nil {
		r.active = make(map[string]bool)
	}
	r.depth++
	r.active[key] = true
	return func() {
		delete(r.active, key)
		r.depth--
	}, true
}

func (r *Resolver) resolveDocType(raw string, file *parser.FileNode) ResolvedType {
	return r.resolveWritten(r.parseType(raw), file)
}

// resolveWritten resolves the names of a type written in the file being
// edited, through its imports.
func (r *Resolver) resolveWritten(rt ResolvedType, file *parser.FileNode) ResolvedType {
	return r.applyEnv(rt, typeEnv{file: file, fileFirst: true})
}

// resolveWrittenIn is resolveWritten for a type written inside class owner: names go through the file's imports, and self and
// static stand for owner.
func (r *Resolver) resolveWrittenIn(rt ResolvedType, owner string, file *parser.FileNode) ResolvedType {
	env := typeEnv{owner: owner, file: file}
	if owner != "" {
		env.static = ResolvedType{FQN: owner}
	}
	return r.applyEnv(rt, envWithFileFirst(env))
}

func (r *Resolver) resolveResolvedType(rt ResolvedType, file *parser.FileNode) ResolvedType {
	if rt.IsEmpty() || (rt.Shape != "" && rt.FQN == "array") {
		return rt
	}

	switch rt.FQN {
	case "self", "static", "$this":
		return rt
	default:
		rt.FQN = r.ResolveClassName(rt.FQN, file)
	}

	for i := range rt.Params {
		rt.Params[i] = r.resolveResolvedType(rt.Params[i], file)
	}

	return rt
}

// inferConstructorGenerics binds a class's @template params from the constructor
// argument type. E.g., new Collection(array<int, Shape>) → Collection<int, Shape>.
func (r *Resolver) inferConstructorGenerics(classFQN string, argType ResolvedType) ResolvedType {
	sym := r.Index.Lookup(classFQN)
	if sym == nil || len(sym.Templates()) == 0 {
		return ResolvedType{}
	}

	// The argument type is array<K, V> or array{shape} — extract K and V
	if argType.FQN != "array" {
		return ResolvedType{}
	}

	var params []ResolvedType
	if len(argType.Params) >= 2 {
		// array<K, V> → bind templates in order
		for i := range sym.Templates() {
			if i < len(argType.Params) {
				params = append(params, argType.Params[i])
			}
		}
	} else if argType.Shape != "" {
		// array{shape} with no generic params — treat as array<string, mixed>
		// This case is for associative arrays passed directly
		params = append(params, ResolvedType{FQN: "string"})
		params = append(params, ResolvedType{FQN: "mixed"})
	}

	if len(params) == 0 {
		return ResolvedType{}
	}
	return ResolvedType{FQN: classFQN, Params: params}
}

// --- Text helpers ---
