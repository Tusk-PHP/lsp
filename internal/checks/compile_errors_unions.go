package checks

import (
	"strings"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

func duplicateType(name string) string {
	return "Duplicate type " + strings.TrimPrefix(name, `\`) + " is redundant"
}

// builtinType returns the lower-case name of a type that isn't a class.
func (c *compileChecker) builtinType(t ast.Type) string {
	n, ok := t.(*ast.NamedType)
	if !ok {
		return ""
	}
	name := c.text(n.Name)
	if token.EqualFold(name, "array") || token.EqualFold(name, "callable") || token.EqualFold(name, "static") {
		return token.FoldName(name)
	}
	return c.builtinTypeName(name)
}

// redundantMember returns the first thing PHP finds redundant in a union.
// Two names of one class are only compared as written: what an import makes
// of them isn't looked up.
func (c *compileChecker) redundantMember(u *ast.UnionType) string {
	for i, m := range u.Types {
		for _, earlier := range u.Types[:i] {
			if message := c.redundantPair(earlier, m); message != "" {
				return message
			}
		}
	}
	object, class := false, false
	for _, m := range u.Types {
		switch c.builtinType(m) {
		case "object":
			object = true
		case "", "static":
			class = true
		}
	}
	if object && class {
		return "Type " + c.text(u) + " contains both object and a class type, which is redundant"
	}
	return ""
}

func (c *compileChecker) redundantPair(earlier, later ast.Type) string {
	a, isA := earlier.(*ast.IntersectionType)
	b, isB := later.(*ast.IntersectionType)
	switch {
	case isA && isB:
		return c.redundantIntersections(a, b)
	case isA && c.hasMember(a, later):
		return c.moreRestrictive(a, later)
	case isB && c.hasMember(b, earlier):
		return c.moreRestrictive(b, earlier)
	case isA || isB:
		return ""
	}
	return c.redundantNames(earlier, later)
}

func (c *compileChecker) redundantNames(earlier, later ast.Type) string {
	x, y := c.builtinType(earlier), c.builtinType(later)
	either := func(a, b string) bool { return x == a && y == b || x == b && y == a }
	split := c.since(token.PHP82) // iterable is Traversable|array
	switch {
	case x == "iterable" && y == "iterable" && split, either("iterable", "array") && split:
		return duplicateType("array")
	case either("iterable", "array"):
		return "Type iterable|array contains both iterable and array, which is redundant"
	case x != "" && x == y && (x != "true" || split):
		return duplicateType(x)
	case x == "" && y == "" && token.EqualFold(c.text(earlier), c.text(later)):
		return duplicateType(c.text(later))
	case (x == "iterable" || y == "iterable") && c.isTraversable(earlier, later) && split:
		return duplicateType("Traversable")
	case (x == "iterable" || y == "iterable") && c.isTraversable(earlier, later):
		return "Type " + c.text(earlier) + "|" + c.text(later) + " contains both iterable and Traversable, which is redundant"
	case (x == "true" || y == "true") && !split:
		return "" // not a type yet, which is reported on its own
	case either("bool", "false"):
		return duplicateType("false")
	case either("bool", "true"):
		return duplicateType("true")
	case either("true", "false") && c.since(token.PHP84):
		return "Type contains both true and false, bool must be used instead"
	case either("true", "false"):
		return "Type contains both true and false, bool should be used instead"
	}
	return ""
}

func (c *compileChecker) moreRestrictive(a *ast.IntersectionType, than ast.Type) string {
	return "Type " + c.bare(a) + " is redundant as it is more restrictive than type " + c.bare(than)
}

func (c *compileChecker) redundantIntersections(a, b *ast.IntersectionType) string {
	aInB, bInA := c.hasMembers(b, a), c.hasMembers(a, b)
	switch {
	case aInB && bInA:
		return "Type " + c.bare(b) + " is redundant with type " + c.bare(a)
	case bInA:
		return c.moreRestrictive(a, b)
	case aInB:
		return c.moreRestrictive(b, a)
	}
	return ""
}

// bare is a type without the parentheses an intersection has in a union.
func (c *compileChecker) bare(t ast.Type) string {
	return strings.Trim(c.text(t), "()")
}

// isTraversable reports whether one of the types is \Traversable. Without the
// backslash it may be another class.
func (c *compileChecker) isTraversable(types ...ast.Type) bool {
	for _, t := range types {
		if token.EqualFold(c.text(t), `\Traversable`) {
			return true
		}
	}
	return false
}

func (c *compileChecker) hasMember(t *ast.IntersectionType, m ast.Type) bool {
	for _, own := range t.Types {
		if token.EqualFold(c.text(own), c.text(m)) {
			return true
		}
	}
	return false
}

// hasMembers reports whether every member of other is one of t's.
func (c *compileChecker) hasMembers(t, other *ast.IntersectionType) bool {
	for _, m := range other.Types {
		if !c.hasMember(t, m) {
			return false
		}
	}
	return true
}

func (c *compileChecker) intersectionError(t *ast.IntersectionType) string {
	for i, m := range t.Types {
		name := c.builtinType(m)
		switch {
		case c.isNamed(m, "self") || c.isNamed(m, "parent"):
			if !c.since(token.PHP85) {
				name = token.FoldName(c.text(m))
			}
		case name == "iterable" && c.since(token.PHP82):
			name = "Traversable|array"
		case name == "true" && !c.since(token.PHP82):
			return ""
		}
		if name != "" {
			return "Type " + name + " cannot be part of an intersection type"
		}
		for _, earlier := range t.Types[:i] {
			if token.EqualFold(c.text(earlier), c.text(m)) {
				return duplicateType(c.text(m))
			}
		}
	}
	return ""
}
