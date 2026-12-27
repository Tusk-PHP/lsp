package resolve

import (
	"slices"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func (r *Resolver) templateMapping(classFQN string) (symbols.TemplateMapping, bool) {
	if r.Index == nil {
		return symbols.TemplateMapping{}, false
	}
	if sym := r.Index.Lookup(classFQN); sym != nil && len(sym.Templates()) > 0 {
		return symbols.TemplateMapping{}, false
	}
	return r.Index.TemplateMappingOf(classFQN)
}

func (r *Resolver) mappedTemplateReturn(classFQN, methodName string, typeParams []ResolvedType) ResolvedType {
	tmpl, ok := r.templateMapping(classFQN)
	if !ok {
		return ResolvedType{}
	}
	retTemplate, ok := tmpl.Methods[methodName]
	if !ok {
		return ResolvedType{}
	}
	if retTemplate == "static" {
		return ResolvedType{FQN: classFQN, Params: typeParams}
	}
	subst := make(map[string]ResolvedType, len(tmpl.Params))
	for i, paramName := range tmpl.Params {
		if i < len(typeParams) {
			subst[paramName] = typeParams[i]
		}
	}
	return substituteTemplate(r.parseType(retTemplate), subst)
}

// substituteTemplate puts the types subst gives in place of the template
// parameters rt names, itself or as its arguments.
func substituteTemplate(rt ResolvedType, subst map[string]ResolvedType) ResolvedType {
	if out, ok := subst[rt.FQN]; ok {
		if rt.isPlainName() {
			out.Nullable = out.Nullable || rt.Nullable
			return out
		}
		rt.FQN = out.FQN
	}
	rt.Params = slices.Clone(rt.Params)
	for i, p := range rt.Params {
		if arg, ok := subst[p.FQN]; ok {
			rt.Params[i] = arg
		}
	}
	return rt
}

// ResolveSymbolTemplateReturn resolves a method return type using the symbol's
// @template declarations and @return docblock. Falls back if the method's
// return type references a template parameter.
func (r *Resolver) ResolveSymbolTemplateReturn(sym *symbols.Symbol, methodName string, typeParams []ResolvedType) ResolvedType {
	if sym == nil || len(sym.Templates()) == 0 || len(typeParams) == 0 {
		return ResolvedType{}
	}

	// Build substitution map from symbol's template params
	subst := make(map[string]ResolvedType)
	for i, tmpl := range sym.Templates() {
		if i < len(typeParams) {
			subst[tmpl.Name] = typeParams[i]
		}
	}

	// Find the method and check if its return type references a template param
	member := r.FindMember(sym.FQN, methodName)
	if member == nil {
		return ResolvedType{}
	}

	declared := r.readShared(member.ReturnType)
	if member.ReturnType == nil {
		declared = r.parseType(r.parseDoc(member.DocComment).Return.Type)
	}
	return substituteTemplate(r.expandTypeAliases(declared, sym.FQN), subst)
}
