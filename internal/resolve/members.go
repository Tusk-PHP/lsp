package resolve

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// FindMember looks up a member (method, property, constant) on a class,
// traversing the inheritance chain and traits via GetClassMembers.
func (r *Resolver) FindMember(classFQN, memberName string) *symbols.Symbol {
	named := r.Index.ClassMembersNamed(classFQN, memberName)
	for _, m := range named {
		if namedExactly(m, memberName) {
			return m
		}
	}
	if len(named) > 0 {
		return named[0]
	}
	return nil
}

type MemberAccess uint8

const (
	PropertyAccess MemberAccess = iota
	ConstantAccess
	CallAccess
)

func MemberAccessOf(called, static bool, name string) MemberAccess {
	switch {
	case called:
		return CallAccess
	case static && !strings.HasPrefix(name, "$"):
		return ConstantAccess
	}
	return PropertyAccess
}

func (a MemberAccess) names(m *symbols.Symbol) bool {
	switch a {
	case CallAccess:
		return m.Kind == symbols.KindMethod
	case ConstantAccess:
		return m.Kind == symbols.KindConstant || m.Kind == symbols.KindEnumCase
	}
	return m.Kind == symbols.KindProperty
}

func (a MemberAccess) reachesMagic() bool {
	return a != ConstantAccess
}

func (a MemberAccess) answeredBy(m *symbols.Symbol, name string) bool {
	return a == CallAccess || m.Kind != symbols.KindMethod || namedExactly(m, name)
}

func namedExactly(m *symbols.Symbol, name string) bool {
	return m.Name == name || m.Name == "$"+name
}

func (r *Resolver) FindAccessedMember(classFQN, memberName string, access MemberAccess) *symbols.Symbol {
	return r.memberOfAny([]string{classFQN}, memberName, access)
}

// memberOfAny finds a member on a value that may be any of classes.
func (r *Resolver) memberOfAny(classes []string, name string, access MemberAccess) *symbols.Symbol {
	if m := r.declaredMemberOf(classes, name, access); m != nil || r.Preferences == nil {
		return m
	}
	for _, class := range classes {
		if m := r.preferredMember(class, name, access); m != nil {
			return m
		}
	}
	return nil
}

// preferredMember looks a member an interface doesn't declare up on the
// classes preferred for it. Only an interface: a class's own members are
// what its value has, whatever subclass the container would give.
func (r *Resolver) preferredMember(classFQN, memberName string, access MemberAccess) *symbols.Symbol {
	if sym := r.Index.Lookup(classFQN); sym == nil || sym.Kind != symbols.KindInterface {
		return nil
	}
	for _, class := range r.Preferences(classFQN) {
		if m := r.declaredMemberOf([]string{class}, memberName, access); m != nil {
			return m
		}
	}
	return nil
}

// declaredMemberOf finds a member one of classes has: the first the access
// names, or else, where PHP would call __get() and the like, the first of
// another kind with the name.
func (r *Resolver) declaredMemberOf(classes []string, memberName string, access MemberAccess) *symbols.Symbol {
	var fallback *symbols.Symbol
	for _, class := range classes {
		for _, m := range r.Index.ClassMembersNamed(class, memberName) {
			if !access.answeredBy(m, memberName) {
				continue
			}
			if access.names(m) {
				return m
			}
			if fallback == nil && access.reachesMagic() {
				fallback = m
			}
		}
	}
	return fallback
}

// MemberTypeResolved returns the fully resolved type including generic params.
// callerFQN is the class the method was called on (for late static binding:
// Category::query() where query is on Model — callerFQN is Category).
// typeContext carries generic params from the caller (e.g., Builder<Category>).
// It's MemberTypeForCall without the call's arguments.
func (r *Resolver) MemberTypeResolved(member *symbols.Symbol, file *parser.FileNode, callerFQN string, typeContext []ResolvedType) ResolvedType {
	return r.MemberTypeForCall(member, file, callerFQN, typeContext, nil)
}

// MemberType returns the resolved type of a member symbol (property type or method return type).
// Falls back to @return/@var docblock annotations when no type hint is present.
func (r *Resolver) MemberType(member *symbols.Symbol, file *parser.FileNode) string {
	var typeName string
	ownerFQN := ownerScopeFQN(member, textpos.Position{}, file)
	switch member.Kind {
	case symbols.KindProperty:
		typeName = member.Type.Text()
		if typeName == "" && member.DocComment != "" {
			if doc := r.parseDoc(member.DocComment); len(doc.Vars) > 0 {
				typeName = doc.Vars[0].Type
			}
		}
	case symbols.KindConstant:
		typeName = member.Type.Text()
	case symbols.KindEnumCase:
		typeName = member.ParentFQN
	case symbols.KindMethod:
		typeName = member.ReturnType.Text()
		if typeName == "" && member.DocComment != "" {
			if doc := parser.ParseDocBlock(member.DocComment); doc.Return.Type != "" {
				typeName = doc.Return.Type
			}
		}
	default:
		return ""
	}
	rt := r.parseType(r.expandTypeAliases(typeName, ownerFQN, file))
	switch rt.FQN {
	case "", "void", "mixed":
		return ""
	case "array":
		return "array"
	case "self", "static", "$this":
		return member.ParentFQN
	}
	if rt.Qualified {
		return rt.FQN
	}
	return r.ResolveClassName(rt.FQN, file)
}
