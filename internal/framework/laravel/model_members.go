package laravel

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// ModelCounterpart returns the other member that a relation or an accessor of
// a model declares under one name: the property ($post->comments) for the
// method (comments()), and the method for the property. It is nil for any
// other member, for an accessor whose property has another name
// (fullName() gives full_name), and for one over a database column, which
// names the property whatever the method is called.
func ModelCounterpart(index *symbols.Index, member *symbols.Symbol) *symbols.Symbol {
	property, method := member, member
	name := strings.TrimPrefix(member.Name, "$")
	switch member.Kind {
	case symbols.KindProperty:
		method = index.Lookup(member.ParentFQN + "::" + name)
	case symbols.KindMethod:
		property = index.Lookup(member.ParentFQN + "::$" + name)
	default:
		return nil
	}
	if property == nil || !property.IsVirtual() || method == nil || method.Kind != symbols.KindMethod || method.IsVirtual() ||
		IsAccessorOverColumn(property) {
		return nil
	}
	if !IsRelationProperty(property) && !IsAccessorProperty(property) && !declaresModelProperty(index, method) {
		return nil
	}
	if member == property {
		return method
	}
	return property
}

// declaresModelProperty reports whether a method returns what makes it a
// relation or an accessor, for a property that a PHPDoc tag declares.
func declaresModelProperty(index *symbols.Index, method *symbols.Symbol) bool {
	return IsAccessorMethod(method) || isOrExtends(index, returnedClass(method), EloquentRelation)
}

// IsAccessorMethod reports whether a model's method is an accessor that
// returns an Attribute.
func IsAccessorMethod(method *symbols.Symbol) bool {
	return returnedClass(method) == EloquentAttribute
}

func returnedClass(method *symbols.Symbol) string {
	return resolve.ParseGenericType(method.ReturnType.Text()).BaseFQN()
}
