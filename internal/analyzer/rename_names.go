package analyzer

import (
	"fmt"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

// reservedClassNames are the names, besides PHP's keywords, that no
// class-like can have, with the version that reserved each.
var reservedClassNames = map[string]token.Version{
	"bool": token.PHP74, "false": token.PHP74, "float": token.PHP74, "int": token.PHP74,
	"iterable": token.PHP74, "null": token.PHP74, "object": token.PHP74, "parent": token.PHP74,
	"self": token.PHP74, "string": token.PHP74, "true": token.PHP74, "void": token.PHP74,
	"mixed": token.PHP80, "never": token.PHP81,
}

// checkVariableName returns why newName, with or without its `$`, can't name
// a variable or parameter, or nil.
func checkVariableName(newName string) error {
	name := strings.TrimPrefix(newName, "$")
	if !isLabel(name) {
		return invalidName(newName, "variable")
	}
	if name == "this" || scope.IsAutoGlobal("$"+name) {
		return reservedName("$"+name, "variable")
	}
	return nil
}

// checkSymbolName returns why sym can't be named newName in the PHP versions
// its file is written for, or nil. uri and source are the document the request
// came from.
func (a *Analyzer) checkSymbolName(sym *symbols.Symbol, newName, uri, source string) error {
	kind := renamedKind(sym)
	if sym.Kind == symbols.KindProperty {
		if !isLabel(strings.TrimPrefix(newName, "$")) {
			return invalidName(newName, kind)
		}
		if err := a.checkPromotedParameters(sym, newName, uri, source); err != nil {
			return err
		}
		return a.checkNameIsFree(sym, newName)
	}
	if !isLabel(newName) {
		return invalidName(newName, kind)
	}
	if nameIsReserved(sym, newName, a.index.GrammarOf(sym.URI).Newest()) {
		return reservedName(newName, kind)
	}
	return a.checkNameIsFree(sym, newName)
}

// checkNameIsFree returns why sym can't be named newName, a valid name for
// it, or nil: it, or a member of a Livewire component whose name follows it,
// would have the name of another declaration.
func (a *Analyzer) checkNameIsFree(sym *symbols.Symbol, newName string) error {
	taken := a.index.NameTaken(sym, newName)
	if taken == nil && a.livewireViews.IsMember(sym) {
		_, links, _ := a.livewireViews.Links(sym)
		for _, link := range links {
			if taken = a.index.NameTaken(link.Symbol, link.Renamed(strings.TrimPrefix(newName, "$"))); taken != nil {
				break
			}
		}
	}
	if taken == nil {
		return nil
	}
	return cantRename(sym, withCall(taken.FQN, taken.Kind)+" is already declared")
}

// checkPromotedParameters returns why a constructor parameter that declares
// prop, or a property of its family, can't be named newName, or nil.
func (a *Analyzer) checkPromotedParameters(prop *symbols.Symbol, newName, uri, source string) error {
	for _, member := range a.referenceTargetOf(prop).family {
		doc, param := a.promotedParameter(member, uri, source)
		if param == nil {
			continue
		}
		if err := checkVariableName(newName); err != nil {
			return err
		}
		if err := checkVariableIsFree(doc, param, newName); err != nil {
			return err
		}
	}
	return nil
}

// checkVariableIsFree returns why binding can't be renamed to newName, a valid
// variable name with or without its `$`, in the scopes that use it, or nil.
func checkVariableIsFree(doc *scope.Document, binding *scope.Binding, newName string) error {
	newName = "$" + strings.TrimPrefix(newName, "$")
	if doc.WouldMerge(binding, newName) {
		return fmt.Errorf("%s is already used in the scope of %s: renaming would mix up the two variables", newName, binding.Name)
	}
	return nil
}

// nameIsReserved reports whether PHP's grammar at version keeps name, a valid
// label, from naming a symbol of sym's kind. A keyword can name a member, but
// not a class, a function or a constant outside a class.
func nameIsReserved(sym *symbols.Symbol, name string, version token.Version) bool {
	keyword := lexer.LexCode(name, version)[0].Kind
	folded := token.FoldName(name)
	switch {
	case sym.Kind == symbols.KindMethod:
		return keyword == token.HaltCompiler
	case sym.Kind == symbols.KindEnumCase, sym.Kind == symbols.KindConstant && sym.ParentFQN != "":
		return keyword == token.HaltCompiler || folded == "class"
	case keyword != token.Identifier:
		return true
	case sym.Kind.IsClassLike():
		since, reserved := reservedClassNames[folded]
		return reserved && since <= version
	case sym.Kind == symbols.KindConstant:
		return folded == "true" || folded == "false" || folded == "null"
	}
	return false
}

// isLabel reports whether name is what PHP's lexer reads as one name after a
// `$`: letters, digits, underscores and any non-ASCII characters, not starting
// with a digit.
func isLabel(name string) bool {
	variable := "$" + name
	tokens := lexer.LexCode(variable, token.Latest)
	return tokens[0].Kind == token.Variable && int(tokens[0].End) == len(variable)
}

func renamedKind(sym *symbols.Symbol) string {
	switch sym.Kind {
	case symbols.KindInterface:
		return "interface"
	case symbols.KindTrait:
		return "trait"
	case symbols.KindEnum:
		return "enum"
	case symbols.KindFunction:
		return "function"
	case symbols.KindMethod:
		return "method"
	case symbols.KindProperty:
		return "property"
	case symbols.KindConstant:
		return "constant"
	case symbols.KindEnumCase:
		return "enum case"
	}
	return "class"
}

// withCall is the name of a symbol as messages write it: with `()` for a
// method or a function.
func withCall(name string, kind symbols.SymbolKind) string {
	if kind == symbols.KindMethod || kind == symbols.KindFunction {
		return name + "()"
	}
	return name
}

func invalidName(name, kind string) error {
	return fmt.Errorf(`"%s" isn't a valid PHP %s name`, name, kind)
}

func reservedName(name, kind string) error {
	return fmt.Errorf(`"%s" is reserved by PHP and can't be the %s's name`, name, kind)
}
