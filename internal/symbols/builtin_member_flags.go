package symbols

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
)

// builtinSetVisibility is the set visibility a property of
// generatedBuiltinClassLikes has from Since on, as in public private(set).
type builtinSetVisibility struct {
	Property   string
	Visibility Visibility
	Since      string
}

// builtinDeprecation says when PHP deprecates a method or constant of
// generatedBuiltinClassLikes: from Since on, or before the oldest version when
// it's empty, and until Until, if PHP took the deprecation back. Message is
// PHP's own.
type builtinDeprecation struct {
	Member  string
	Since   string
	Until   string
	Message string
}

func builtinSetVisibilityIn(fqn, version string) Visibility {
	i, found := slices.BinarySearchFunc(generatedBuiltinSetVisibilities, fqn, func(s builtinSetVisibility, fqn string) int {
		return strings.Compare(s.Property, fqn)
	})
	if !found || !builtinInVersion(generatedBuiltinSetVisibilities[i].Since, "", version) {
		return VisibilityNone
	}
	return generatedBuiltinSetVisibilities[i].Visibility
}

// builtinDeprecationIn returns the #[\Deprecated] attribute the member fqn has
// in version, or nil. PHP 8.4 and later declare it so; it stands for the
// deprecation in older versions too.
func builtinDeprecationIn(fqn, version string) []Attribute {
	i, found := slices.BinarySearchFunc(generatedBuiltinDeprecations, fqn, func(d builtinDeprecation, fqn string) int {
		return strings.Compare(d.Member, fqn)
	})
	if !found {
		return nil
	}
	d := &generatedBuiltinDeprecations[i]
	if !builtinInVersion(d.Since, d.Until, version) {
		return nil
	}
	var args parser.AttributeArgs
	if d.Since != "" {
		args = append(args, parser.AttributeArg{Name: "since", Value: "'" + d.Since + "'"})
	}
	if d.Message != "" {
		args = append(args, parser.AttributeArg{Name: "message", Value: "'" + d.Message + "'"})
	}
	return []Attribute{{Name: `\Deprecated`, FQN: "Deprecated", Args: args}}
}

// inheritMemberFlags gives a member a later builtin layer redeclares the set
// visibility and deprecation of earlier, the same member in an earlier layer,
// where it declares none itself.
func inheritMemberFlags(member, earlier *Symbol) {
	if member.Kind != earlier.Kind {
		return
	}
	if member.SetVisibility == VisibilityNone {
		member.SetVisibility = earlier.SetVisibility
	}
	if deprecated := earlier.Attribute("Deprecated"); deprecated != nil && member.Attribute("Deprecated") == nil {
		member.SetAttributes(append(slices.Clone(member.Attributes()), *deprecated))
	}
}
