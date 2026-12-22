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
		if a.promotedParameterOwner(sym, uri, source) != nil {
			return checkVariableName(newName)
		}
		if !isLabel(strings.TrimPrefix(newName, "$")) {
			return invalidName(newName, kind)
		}
		return nil
	}
	if !isLabel(newName) {
		return invalidName(newName, kind)
	}
	if nameIsReserved(sym, newName, a.index.GrammarOf(sym.URI).Newest()) {
		return reservedName(newName, kind)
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

func invalidName(name, kind string) error {
	return fmt.Errorf(`"%s" isn't a valid PHP %s name`, name, kind)
}

func reservedName(name, kind string) error {
	return fmt.Errorf(`"%s" is reserved by PHP and can't be the %s's name`, name, kind)
}
