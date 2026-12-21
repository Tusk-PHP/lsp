package symfony

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

// ParameterKind says what a parameter argument names: a container
// parameter, or an environment variable read through `%env(…)%`.
type ParameterKind uint8

const (
	ParameterContainer ParameterKind = iota
	ParameterEnv
)

// ParameterContext is a string argument that names a container parameter
// or an environment variable. Name is the whole name the string holds and
// Partial the part of it before the cursor. Close is what completion appends
// after the name to finish the reference, such as the closing `%` of
// `'%kernel.project_dir'`, when the string doesn't have it yet.
type ParameterContext struct {
	Kind    ParameterKind
	Name    string
	Partial string
	Close   string
}

const (
	autowireAttribute    = "Autowire"
	envReferencePrefix   = "%env("
	envReferenceSuffix   = ")%"
	parameterDelimiter   = "%"
	configuratorParam    = "param"
	configuratorEnv      = "env"
	parameterBagGet      = "get"
	parameterBagHas      = "has"
	containerGetParam    = "getParameter"
	containerHasParam    = "hasParameter"
	autowireValueArgName = "value"
)

// parameterOwnerFQNs are the classes and interfaces whose getParameter()
// and hasParameter() take a parameter name.
var parameterOwnerFQNs = []string{
	`Symfony\Bundle\FrameworkBundle\Controller\AbstractController`,
	`Symfony\Component\DependencyInjection\ContainerInterface`,
}

// parameterBagFQNs are the interfaces whose get() and has() take a
// parameter name.
var parameterBagFQNs = []string{
	`Symfony\Component\DependencyInjection\ParameterBag\ParameterBagInterface`,
	`Symfony\Component\DependencyInjection\ParameterBag\ContainerBagInterface`,
}

// KernelParameter is a parameter the Symfony kernel defines itself, with no
// configuration file to go to.
type KernelParameter struct {
	Name        string
	Description string
}

// KernelParameters are the parameters every Symfony kernel defines, from
// Kernel::getKernelParameters.
var KernelParameters = []KernelParameter{
	{"kernel.build_dir", "Directory of the build artifacts"},
	{"kernel.bundles", "Enabled bundles by name"},
	{"kernel.bundles_metadata", "Enabled bundles' paths and namespaces"},
	{"kernel.cache_dir", "Cache directory of the environment"},
	{"kernel.charset", "Charset of the application"},
	{"kernel.container_class", "Class name of the compiled container"},
	{"kernel.debug", "Whether debug mode is on"},
	{"kernel.environment", "Kernel environment, such as dev or prod"},
	{"kernel.logs_dir", "Log directory"},
	{"kernel.project_dir", "Project root directory"},
	{"kernel.runtime_environment", "Runtime environment, from APP_RUNTIME_ENV"},
	{"kernel.runtime_mode", "Runtime mode, such as web=1 or worker=1"},
	{"kernel.secret", "Application secret, from framework.secret"},
	{"kernel.share_dir", "Shared cache directory"},
}

// ParameterArg recognizes a string argument that names a container
// parameter or an environment variable:
//
//   - `getParameter('…')` and `hasParameter('…')` on an AbstractController
//     (as `$this` in a controller) or a ContainerInterface;
//   - `get('…')` and `has('…')` on a ParameterBagInterface (or a
//     ContainerBagInterface), whose type receiverType tells;
//   - `param('…')` and `env('…')` in a ContainerConfigurator file;
//   - `#[Autowire(param: '…')]`, `#[Autowire(env: '…')]`, and
//     `#[Autowire('%…%')]` or `#[Autowire('%env(…)%')]`.
//
// receiverType tells the receiver's type for those method calls; a receiver
// whose type it can't tell is not taken for one.
func ParameterArg(index *symbols.Index, arg ast.CallArg, receiverType func(ast.Expr) string) (*ParameterContext, bool) {
	if arg.InArray || arg.Value != ast.ArgString {
		return nil, false
	}
	if arg.Attribute {
		return autowireArg(arg)
	}
	if arg.Index != 0 || arg.Name != "" {
		return nil, false
	}
	switch {
	case arg.Function != "":
		switch ast.LastSegment(arg.Function) {
		case configuratorParam:
			return plainName(ParameterContainer, arg), true
		case configuratorEnv:
			return plainName(ParameterEnv, arg), true
		}
	case arg.Receiver != nil && !arg.Static:
		switch arg.Method {
		case containerGetParam, containerHasParam:
			if receiverType != nil && isSubtypeOfAny(index, receiverType(arg.Receiver), parameterOwnerFQNs) {
				return plainName(ParameterContainer, arg), true
			}
		case parameterBagGet, parameterBagHas:
			if receiverType != nil && IsParameterBag(index, receiverType(arg.Receiver)) {
				return plainName(ParameterContainer, arg), true
			}
		}
	}
	return nil, false
}

func autowireArg(arg ast.CallArg) (*ParameterContext, bool) {
	if ast.LastSegment(arg.Class) != autowireAttribute {
		return nil, false
	}
	switch {
	case arg.Name == "param":
		return plainName(ParameterContainer, arg), true
	case arg.Name == "env":
		return plainName(ParameterEnv, arg), true
	case arg.Name == autowireValueArgName || arg.Name == "" && arg.Index == 0:
		return referenceIn(arg)
	}
	return nil, false
}

func plainName(kind ParameterKind, arg ast.CallArg) *ParameterContext {
	return &ParameterContext{Kind: kind, Name: arg.Text, Partial: arg.Partial}
}

// referenceIn reads the `%name%` or `%env(NAME)%` reference a string opens
// with, such as an Autowire value. An env processor prefix, as in
// `%env(int:PORT)%`, is left out of the name.
func referenceIn(arg ast.CallArg) (*ParameterContext, bool) {
	if arg.Value == ast.ArgEmpty || !strings.HasPrefix(arg.Partial, parameterDelimiter) {
		return nil, false
	}
	rest := arg.Text[len(arg.Partial):]
	if strings.HasPrefix(arg.Text, envReferencePrefix) {
		partial, ok := strings.CutPrefix(arg.Partial, envReferencePrefix)
		if !ok || strings.Contains(partial, ")") {
			return nil, false
		}
		name := arg.Text[len(envReferencePrefix):]
		name, _, _ = strings.Cut(name, ")")
		name = name[strings.LastIndexByte(name, ':')+1:]
		partial = partial[strings.LastIndexByte(partial, ':')+1:]
		ctx := &ParameterContext{Kind: ParameterEnv, Name: name, Partial: partial}
		if !strings.Contains(rest, envReferenceSuffix) {
			ctx.Close = envReferenceSuffix
		}
		return ctx, true
	}
	partial := arg.Partial[len(parameterDelimiter):]
	if strings.Contains(partial, parameterDelimiter) {
		return nil, false
	}
	name, _, _ := strings.Cut(arg.Text[len(parameterDelimiter):], parameterDelimiter)
	ctx := &ParameterContext{Kind: ParameterContainer, Name: name, Partial: partial}
	if !strings.Contains(rest, parameterDelimiter) {
		ctx.Close = parameterDelimiter
	}
	return ctx, true
}

// IsParameterBag reports whether fqn is Symfony's ParameterBagInterface or
// ContainerBagInterface, or a type that extends or implements one.
func IsParameterBag(index *symbols.Index, fqn string) bool {
	return isSubtypeOfAny(index, fqn, parameterBagFQNs)
}

func isSubtypeOfAny(index *symbols.Index, fqn string, supertypes []string) bool {
	fqn = strings.TrimPrefix(fqn, `\`)
	if fqn == "" {
		return false
	}
	return slices.ContainsFunc(supertypes, func(super string) bool {
		return fqn == super || index != nil && index.IsSubtypeOf(fqn, super)
	})
}

// AutowireService is the service id an argument of #[Autowire] names:
// `service: 'id'` (the second positional argument), or a value that is a
// service reference, '@id'.
func AutowireService(arg ast.CallArg) (string, bool) {
	if !arg.Attribute || arg.InArray || arg.Value != ast.ArgString || ast.LastSegment(arg.Class) != autowireAttribute {
		return "", false
	}
	switch {
	case arg.Name == "service" || arg.Name == "" && arg.Index == 1:
		return arg.Text, arg.Text != ""
	case arg.Name == autowireValueArgName || arg.Name == "" && arg.Index == 0:
		if id, ok := strings.CutPrefix(arg.Text, "@"); ok && id != "" && !strings.HasPrefix(id, "@") {
			return id, true
		}
	}
	return "", false
}
