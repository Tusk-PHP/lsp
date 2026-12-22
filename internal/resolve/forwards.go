package resolve

import (
	"github.com/Tusk-PHP/parser/token"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A class can hand calls to members it doesn't have to another type, as
// Laravel's Eloquent Model does: Category::where() runs on a fresh
// Builder<Category>. A framework registers these with the index
// (symbols.Index.SetCallForwards). Unlike @mixin, the call's result is the
// forwarded type's, so a fluent builder method gives back the builder, not
// the model.

// ForwardTypes returns the types rt's class, or one of its ancestors,
// forwards calls to, with `static` as rt.
func (r *Resolver) ForwardTypes(rt ResolvedType) []ResolvedType {
	if r.Index == nil || rt.FQN == "" || IsBuiltinTypeName(rt.FQN) {
		return nil
	}
	var out []ResolvedType
	for _, cls := range append([]string{rt.FQN}, r.Index.GetInheritanceChain(rt.FQN)...) {
		for _, raw := range r.Index.CallForwards(cls) {
			env := typeEnv{static: rt, owner: cls}
			if t := r.applyEnv(r.parseType(raw), env); !t.IsEmpty() && !IsBuiltinTypeName(t.FQN) {
				out = append(out, t)
			}
		}
	}
	return out
}

// ForwardedReceiver returns the type a call of name on rt actually runs on
// when rt's class doesn't have the member, nor any @mixin it names, but
// forwards it: Builder<Category> for Category::where(). ok is false when rt
// has the member itself or nothing it forwards to does.
func (r *Resolver) ForwardedReceiver(rt ResolvedType, name string, access MemberAccess) (ResolvedType, bool) {
	if !access.reachesMagic() {
		return ResolvedType{}, false
	}
	if m, _ := r.FindMemberOn(rt, name, access); m != nil {
		// A #[Scope] method is declared on the model under the name it's
		// called by, but it's protected: Category::active() still goes
		// through the builder.
		if access == CallAccess {
			for _, fwd := range r.ForwardTypes(rt) {
				if r.ScopeMethod(fwd, name) == m {
					return fwd, true
				}
			}
		}
		return ResolvedType{}, false
	}
	for _, fwd := range r.ForwardTypes(rt) {
		if m, _ := r.FindMemberOn(fwd, name, access); m != nil {
			return fwd, true
		}
		if access == CallAccess && r.ScopeMethod(fwd, name) != nil {
			return fwd, true
		}
	}
	return ResolvedType{}, false
}

// LookupMember finds the member name for a reader such as hover or go to
// definition: on rt's class, then the @mixin types it names, then the types
// it forwards calls to. owner is the type it was found on.
func (r *Resolver) LookupMember(rt ResolvedType, name string, access MemberAccess) (*symbols.Symbol, ResolvedType) {
	if m, owner := r.FindMemberOn(rt, name, access); m != nil {
		return m, owner
	}
	if access == CallAccess {
		if m := r.ScopeMethod(rt, name); m != nil {
			return m, rt
		}
	}
	for _, fwd := range r.ForwardTypes(rt) {
		if m, owner := r.FindMemberOn(fwd, name, access); m != nil {
			return m, owner
		}
		if access == CallAccess {
			if m := r.ScopeMethod(fwd, name); m != nil {
				return m, fwd
			}
		}
	}
	return nil, ResolvedType{}
}

// AccessedMemberOn finds the member an access names on its receiver: the
// method for a call, the constant or enum case for X::NAME and the property
// otherwise, then for a call or a property the same name through the class's
// mixins and forwards, with the receiver's type arguments.
func (r *Resolver) AccessedMemberOn(owner ResolvedType, name string, access MemberAccess) *symbols.Symbol {
	if m := r.FindAccessedMember(owner.BaseFQN(), name, access); m != nil || !access.reachesMagic() || owner.FQN == "" {
		return m
	}
	for _, rt := range [...]ResolvedType{{FQN: owner.BaseFQN()}, owner} {
		for _, via := range [...]MemberAccess{CallAccess, PropertyAccess} {
			if m, _ := r.LookupMember(rt, name, via); m != nil && access.answeredBy(m, name) {
				return m
			}
		}
	}
	return nil
}

// Local scopes: a query builder with a scope convention (see
// symbols.ScopeConvention) runs ->active() as its model's scopeActive() or
// #[Scope] active() method, and gives back the builder. A macro a trait of
// the model adds to the builder is reached the same way.

// ScopeMethod returns the method a call of name on the builder type rt runs
// as a scope of its model, or the @method tag that declares it as a macro. It
// is nil when rt has no scope convention, no model type argument, or neither.
func (r *Resolver) ScopeMethod(rt ResolvedType, name string) *symbols.Symbol {
	conv, model, ok := r.scopeConvention(rt)
	if !ok || name == "" {
		return nil
	}
	if conv.Prefix != "" {
		if m := r.FindAccessedMember(model, conv.Prefix+strings.ToUpper(name[:1])+name[1:], CallAccess); isScope(m, conv, true) {
			return m
		}
	}
	if conv.Attribute != "" {
		if m := r.FindAccessedMember(model, name, CallAccess); isScope(m, conv, false) {
			return m
		}
	}
	for _, trait := range r.macroTraits(conv, model) {
		if m := r.Index.Lookup(trait + "::" + name); isMacro(m) {
			return m
		}
	}
	return nil
}

// scopeCallType is what calling the scope or macro m on the builder type rt
// gives: rt itself, unless a macro declares something else, such as the model
// restoreOrCreate() returns.
func (r *Resolver) scopeCallType(rt ResolvedType, m *symbols.Symbol, currentFile *parser.FileNode, site *CallSite) ResolvedType {
	if !isMacro(m) {
		return rt
	}
	declared := r.MemberTypeForCall(m, currentFile, rt.Params[0].BaseFQN(), nil, site)
	for _, part := range declared.Parts() {
		if _, ok := r.scopeConventionOf(part.FQN); ok {
			return rt
		}
	}
	return declared
}

// macroTraits are the traits of the convention that model uses.
func (r *Resolver) macroTraits(conv symbols.ScopeConvention, model string) []string {
	var used []string
	for _, trait := range conv.MacroTraits {
		if r.Index.IsSubtypeOf(model, trait) {
			used = append(used, trait)
		}
	}
	return used
}

// Scope is a local scope or macro a builder type can call: its name and the
// method that implements or declares it.
type Scope struct {
	Name   string
	Method *symbols.Symbol
}

// Scopes lists the local scopes the builder type rt can call, for
// completion.
func (r *Resolver) Scopes(rt ResolvedType) []Scope {
	conv, model, ok := r.scopeConvention(rt)
	if !ok {
		return nil
	}
	var out []Scope
	seen := map[string]bool{}
	for _, trait := range r.macroTraits(conv, model) {
		for _, m := range r.Index.GetClassMembers(trait) {
			if isMacro(m) && !seen[m.Name] {
				seen[m.Name] = true
				out = append(out, Scope{Name: m.Name, Method: m})
			}
		}
	}
	for _, m := range r.Index.GetClassMembers(model) {
		name := ""
		switch {
		case conv.Prefix != "" && len(m.Name) > len(conv.Prefix) && strings.HasPrefix(m.Name, conv.Prefix) && isScope(m, conv, true):
			rest := m.Name[len(conv.Prefix):]
			name = string(token.LowerASCII(rest[0])) + rest[1:] // lcfirst(), ASCII like PHP
		case isScope(m, conv, false):
			name = m.Name
		}
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, Scope{Name: name, Method: m})
		}
	}
	return out
}

// scopeConvention finds rt's scope convention, on its class or an ancestor,
// and the model class it's for: rt's first type argument.
func (r *Resolver) scopeConvention(rt ResolvedType) (symbols.ScopeConvention, string, bool) {
	if r.Index == nil || rt.FQN == "" || len(rt.Params) == 0 || IsBuiltinTypeName(rt.FQN) {
		return symbols.ScopeConvention{}, "", false
	}
	model := rt.Params[0].BaseFQN()
	if model == "" || IsBuiltinTypeName(model) {
		return symbols.ScopeConvention{}, "", false
	}
	conv, ok := r.scopeConventionOf(rt.FQN)
	return conv, model, ok
}

func (r *Resolver) scopeConventionOf(class string) (symbols.ScopeConvention, bool) {
	for _, cls := range append([]string{class}, r.Index.GetInheritanceChain(class)...) {
		if conv, ok := r.Index.ScopeConventionOf(cls); ok {
			return conv, true
		}
	}
	return symbols.ScopeConvention{}, false
}

// isMacro reports whether m is a builder macro of a trait, declared by an
// @method static tag; the trait's real methods are the model's own.
func isMacro(m *symbols.Symbol) bool {
	return m != nil && m.Kind == symbols.KindMethod && m.IsStatic() && m.IsVirtual()
}

// isScope reports whether m is a scope method by the convention: an instance
// method named with the prefix, or one with the scope attribute.
func isScope(m *symbols.Symbol, conv symbols.ScopeConvention, byPrefix bool) bool {
	if m == nil || m.Kind != symbols.KindMethod || m.IsStatic() {
		return false
	}
	if byPrefix {
		return true
	}
	return conv.Attribute != "" && m.Attribute(conv.Attribute) != nil
}
