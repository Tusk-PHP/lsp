package resolve

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// ReturnsCallingClass reports whether a method returns the class it was called
// on: `static`, `$this`, or `self` (possibly nullable). For `$child->copy()`
// declared in Base as `: self`, that's the object's own class at runtime, so
// callers treat all three alike and use the class the method was called on.
func (r *Resolver) ReturnsCallingClass(member *symbols.Symbol) bool {
	if member == nil || member.Kind != symbols.KindMethod {
		return false
	}
	switch r.declaredType(member).FQN {
	case "static", "self", "$this":
		return true
	}
	return false
}

// declaredType returns a member's return type (or a property's type) as its
// declaration writes it, choosing between its native type and its PHPDoc type,
// with its class's type aliases expanded.
func (r *Resolver) declaredType(member *symbols.Symbol) ResolvedType {
	owner := ownerScopeFQN(member, textpos.Position{}, nil)
	var declared ResolvedType
	switch member.Kind {
	case symbols.KindMethod:
		declared = r.preferDocType(r.readShared(member.ReturnType), r.parseType(r.parseDoc(member.DocComment).Return.Type), member.Templates(), owner)
	case symbols.KindProperty:
		var doc ResolvedType
		if member.DocComment != "" && strings.Contains(member.DocComment, "var") {
			if d := r.parseDoc(member.DocComment); len(d.Vars) > 0 {
				doc = r.parseType(d.Vars[0].Type)
			}
		}
		declared = r.preferDocType(r.readShared(member.Type), doc, nil, owner)
	}
	return r.expandTypeAliases(declared, owner)
}

// saysNothing reports whether rt is no type at all, not even null.
func (rt ResolvedType) saysNothing() bool {
	return rt.IsEmpty() && !rt.Nullable
}

// saysOnlyMixed reports whether a PHPDoc type is only mixed, null or both.
func saysOnlyMixed(doc ResolvedType) bool {
	parts := doc.Parts()
	for _, part := range parts {
		if part.FQN != "mixed" && part.FQN != "null" {
			return false
		}
	}
	return len(parts) > 0
}

// preferDocType is the PHPDoc type when it says more than the native one
// (docSaysMore), else the native one.
func (r *Resolver) preferDocType(native, doc ResolvedType, methodTemplates []symbols.TemplateParam, ownerFQN string) ResolvedType {
	if r.docSaysMore(native, doc, methodTemplates, ownerFQN) {
		return doc
	}
	return native
}

// docSaysMore picks between a member's native type and its PHPDoc type the
// way PHPStan does: the PHPDoc type is used when it says more, as a template, a
// generic, a shape, a callable signature, a narrower union or a subclass, and
// the native type is kept when the PHPDoc is vaguer or contradicts it.
func (r *Resolver) docSaysMore(native, doc ResolvedType, methodTemplates []symbols.TemplateParam, ownerFQN string) bool {
	if doc.saysNothing() {
		return false
	}
	if native.saysNothing() {
		return true
	}
	if native.isPlainName() && len(native.Union) == 0 && len(native.Intersection) == 0 {
		switch token.FoldName(native.FQN) {
		case "string", "int", "bool", "float":
			// A scalar's PHPDoc is only read for what it can tell a reader of
			// classes: a conditional type or a template.
			return !saysOnlyMixed(doc) && (doc.hasConditional() || r.mentionsTemplate(doc, methodTemplates, ownerFQN))
		case "object", "mixed", "array", "iterable", "callable", "closure", "traversable",
			"iterator", "iteratoraggregate", "generator", "static", "self", "$this":
			return !saysOnlyMixed(doc)
		}
	}
	if saysOnlyMixed(doc) || doc.isPlainName() && !doc.Nullable && len(doc.Union) == 0 && token.EqualFold(doc.FQN, "object") {
		return false
	}
	if doc.hasConditional() || r.mentionsTemplate(doc, methodTemplates, ownerFQN) {
		return true
	}
	docRT := r.applyEnv(doc, typeEnv{owner: ownerFQN})
	if docRT.IsEmpty() {
		return false
	}
	// Every class in the PHPDoc type must be the native class or below it.
	nativeClasses := native.ClassNames()
	for _, part := range docRT.Parts() {
		if part.FQN == "" || IsBuiltinTypeName(part.FQN) {
			if part.FQN == "" || native.FQN == part.FQN || len(native.Union) > 0 {
				continue
			}
			return false
		}
		if !slices.ContainsFunc(nativeClasses, func(class string) bool {
			return token.EqualFold(class, part.FQN) || r.Index != nil && r.Index.IsSubtypeOf(part.FQN, class)
		}) {
			return false
		}
	}
	return true
}

// mentionsTemplate reports whether a PHPDoc type names a template of the
// method or of the class that declares it.
func (r *Resolver) mentionsTemplate(doc ResolvedType, methodTemplates []symbols.TemplateParam, ownerFQN string) bool {
	var classTemplates []symbols.TemplateParam
	if ownerFQN != "" && r.Index != nil {
		if sym := r.Index.Lookup(ownerFQN); sym != nil {
			classTemplates = sym.Templates()
		}
	}
	if len(methodTemplates)+len(classTemplates) == 0 {
		return false
	}
	found := false
	doc.transform(func(t ResolvedType) ResolvedType {
		if found || len(t.Params) > 0 {
			return t
		}
		for _, list := range [][]symbols.TemplateParam{methodTemplates, classTemplates} {
			for _, tp := range list {
				if tp.Name == t.FQN {
					found = true
				}
			}
		}
		return t
	})
	return found
}
