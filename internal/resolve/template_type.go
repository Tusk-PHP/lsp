package resolve

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/types"
)

// withDefaults binds the templates of owner that subst leaves unbound to
// their default, else their bound, as PHPStan reads a generic class written
// without arguments: ProductCollection, declared `@template TElement of
// ProductEntity = ProductEntity`, passes ProductEntity up to its parent.
// A template with neither stays unbound. subst is zipTemplates' map for
// tmpls, never nil when there are templates to bind.
func (r *Resolver) withDefaults(subst map[string]ResolvedType, tmpls []symbols.TemplateParam, owner string) map[string]ResolvedType {
	for _, t := range tmpls {
		fallback := cmp.Or(t.Default, t.Bound)
		if fallback == nil {
			continue
		}
		if _, ok := subst[t.Name]; ok {
			continue
		}
		subst[t.Name] = r.templateFallback(fallback, t.Name, typeEnv{subst: subst, owner: owner})
	}
	return subst
}

// templateFallback is the type that declared, the default or the bound of the
// template name of env.owner, gives it. One that leads back to itself, as
// `T of value-of<Child>` on a class that Child extends, ends in mixed.
func (r *Resolver) templateFallback(declared *types.Shared, name string, env typeEnv) ResolvedType {
	exit, ok := r.enterResolution("template|" + env.owner + "|" + name)
	if !ok {
		return ResolvedType{FQN: "mixed"}
	}
	defer exit()
	return r.applyEnv(r.readShared(declared), env)
}

// templateTypeOf works out template-type<T, Class, 'Name'>: the type T
// gives the template Name of Class, one of T's ancestors. While T isn't
// known it is Name's bound, or the operator as written when Name has none.
func (r *Resolver) templateTypeOf(t ResolvedType, env typeEnv) ResolvedType {
	if len(t.Params) != 3 {
		return t
	}
	class := t.Params[1].FQN
	// PHPStan takes the name as a string literal only.
	name := strings.Trim(t.Params[2].Literal, `'"`)
	tmpls := r.templatesOf(class)
	at := slices.IndexFunc(tmpls, func(p symbols.TemplateParam) bool { return p.Name == name })
	if at < 0 {
		return t
	}
	// Working out T's arguments for Class reads T's @extends, which may
	// hold this same template-type<>: the request's guard cuts such a cycle
	// (and too deep a chain) and the bound is used instead.
	if target := t.Params[0]; target.FQN != "" && !IsBuiltinTypeName(target.FQN) {
		if done, ok := r.enterGuard("template-type:"+target.String()+"|"+class+"|"+name, false); ok {
			args, found := r.AncestorTypeArgs(target.FQN, target.Params, class)
			done()
			if found && at < len(args) && !args[at].IsEmpty() {
				return args[at]
			}
		}
	}
	if bound := tmpls[at].Bound; bound != nil {
		return r.applyEnv(r.readShared(bound), typeEnv{owner: class})
	}
	return t
}
